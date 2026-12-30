package outside

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent/embedded"
	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/namedfiles"
	"AtlHyper/atlhyper_agent/nodemetrics"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

var log = logger.Module("Agent")

const (
	// lookEvery 多久看一次这台机器：Docker 起来了没有、网桥有没有地址、各块跑没跑起来
	lookEvery = 5 * time.Second
	// askEvery 多久问一次主控收什么，顺便再看一遍日志读不读得了
	askEvery = time.Minute
	// settleWithin 刚起来、刚换过之后，最多等多久再报：等各块跑起来，等问到 systemd 的定时器
	settleWithin = 20 * time.Second
)

// Agent 一台外面的机器上的程序
type Agent struct {
	settings Settings
	master   *master
	docker   *dockerGate
	named    *namedfiles.Gate

	machine, dockerPart, apps *part

	plan     machine.Plan // 现在照着收的；还没有问到过为空
	askedAt  time.Time
	lost     bool      // 上一次没有问到
	settling time.Time // 什么时候起来、换过的

	journal machine.ReadState
	files   []machine.FileState
	ports   ports
	told    string // 主控已经收下的那一份报告
	updates *updates
}

// Run 跑到 ctx 取消、各块手里的都停好
func Run(ctx context.Context, s Settings) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	a := &Agent{settings: s, master: newMaster(s.Master, s.Token), docker: newDockerGate(s.Docker, filepath.Join(s.inState(machineconfig.DockerStateDir), "docker.sock"))}
	a.updates = newUpdates(s, a.master)
	allowed, err := namedfiles.ReadList(s.NamedFiles)
	if err != nil { // 说不出准许哪些，就一个都不读
		log.Error("读不了准许读哪些文件的名单，点名的文件都先不收", "file", s.NamedFiles, "err", err)
	}
	if a.named, err = namedfiles.NewGate(s.namedDir(), allowed); err != nil {
		return err
	}
	go a.named.Keep(ctx)
	stuck := func(err error) { cancel(err) }
	a.machine, a.dockerPart, a.apps = newPart("machine", stuck), newPart("docker", stuck), newPart("apps", stuck)
	log.Info("Agent 启动", "version", buildinfo.Version(), "collector", embedded.LibraryVersion(), "master", s.Master)

	if err := a.docker.serve(ctx); err != nil {
		log.Warn("看不了 Docker：自己的套接字开不起来", "err", err)
	}
	if a.recall(); a.plan.Revision != "" { // 先照上一次的收起来，再去问：主控要是连不上，等它回答要等很久
		a.lookAtLogs(ctx)
		a.askedAt = time.Now().Add(lookEvery - askEvery)
	}
	var parts sync.WaitGroup
	for _, p := range []*part{a.machine, a.dockerPart, a.apps} {
		parts.Go(func() { p.keep(ctx) })
	}
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for ctx.Err() == nil {
		a.look(ctx)
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	parts.Wait()
	if err := context.Cause(ctx); errors.Is(err, errStuck) {
		return err
	}
	return nil
}

// look 看一遍，各块照着现在的样子跑，变了的报给主控
func (a *Agent) look(ctx context.Context) {
	if a.ask(ctx); a.plan.Revision == "" {
		return // 一次都没有问到过，不知道要收什么
	}
	here := machineconfig.Here{Master: a.master.address, Token: a.settings.Token, StateRoot: a.settings.StateRoot, Runs: a.settings.Runs, MetricsEvery: a.settings.MetricsEvery, NamedFiles: a.settings.namedDir(), Journal: a.journal == machine.ReadOK}
	a.files = a.named.Want(a.plan.Files)
	report := machine.Report{Revision: a.plan.Revision, Program: buildinfo.Version(), Built: buildinfo.Built(), Arch: runtime.GOARCH, Files: a.files,
		Updater: a.updates.mode, Update: a.updates.look(ctx, a.plan.Update)}
	if a.plan.Logs != machine.LogsOff {
		report.Logs = a.journal
	}
	switch nodemetrics.Timers() {
	case nodemetrics.TimersReadOK:
		report.Timers = machine.ReadOK
	case nodemetrics.TimersUnreadable:
		report.Timers = machine.ReadDenied
	}
	a.setMachine(here)
	a.setDocker(ctx, here, &report)
	a.setApps(here, &report)
	report.Rerun = a.needsRerun(report)
	told := a.tell(ctx, report)
	a.updates.handOver(ctx, told && !a.lost)
	a.updates.prove(ctx, a.machine.state() == partRunning && nodemetrics.MachineRead())
}

// ask 问主控收什么；日志读不读得了也在这时再看一遍
func (a *Agent) ask(ctx context.Context) {
	if never := a.plan.Revision == ""; time.Since(a.askedAt) < askEvery && !never {
		return
	}
	a.askedAt = time.Now()
	plan, err := a.master.plan(ctx)
	if err != nil {
		if !a.lost && ctx.Err() == nil {
			log.Warn("没有问到主控要收什么，先照原来的收", "err", err)
		}
		a.lost = true
	} else {
		a.lost = false
		if a.plan.Revision != plan.Revision {
			log.Info("照主控说的收", "revision", plan.Revision, "logs", plan.Logs, "docker", plan.Docker, "apps", plan.Apps, "files", len(plan.Files))
			if len(plan.Unknown) > 0 {
				log.Warn("主控说的有几样这一版不认得，先不收：再跑一次安装的命令，换成新的一版", "unknown", plan.Unknown)
			}
			a.settling = time.Now()
		}
		if a.plan.Encode() != plan.Encode() || !slices.Equal(a.plan.Unknown, plan.Unknown) {
			a.plan = plan
			a.remember()
		}
	}
	a.lookAtLogs(ctx)
}

// lookAtLogs 系统日志现在读不读得了
func (a *Agent) lookAtLogs(ctx context.Context) {
	if a.plan.Logs != machine.LogsOff && a.journal != machine.ReadOK {
		a.journal = lookAtJournal(ctx)
	}
}

// rememberedPlan 主控上一次说的收什么，记在盘上：机器重启时连不上主控，照样收、照样存着
func (a *Agent) rememberedPlan() string {
	return filepath.Join(a.settings.inState(machineconfig.StateDir), "plan")
}

func (a *Agent) remember() {
	if err := writeWhole(a.rememberedPlan(), a.plan.Encode()); err != nil {
		log.Warn("没有记下收什么：下次起来时连不上主控就不知道收什么", "err", err)
	}
}

func (a *Agent) recall() {
	content, err := os.ReadFile(a.rememberedPlan())
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		a.plan, err = machine.ParsePlan(string(content))
	}
	if err != nil {
		log.Warn("上一次记下的收什么读不了，等主控说", "err", err)
	}
	a.settling = time.Now()
}

func writeWhole(file, content string) error {
	if err := os.WriteFile(file+".new", []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

func (a *Agent) setMachine(here machineconfig.Here) {
	config, err := here.Machine(a.plan)
	if err != nil {
		log.Error("生成不了机器自己的配置", "err", err)
		return
	}
	want := wanted{config: config}
	if a.plan.Logs == machine.LogsOff && len(a.plan.Unknown) == 0 { // 以后再打开时从那时候起，不把中间的都补上来
		want.forget = []string{a.settings.inState(machineconfig.StateDir) + "/receiver_journald_*"}
	}
	a.machine.set(want)
}

func (a *Agent) setDocker(ctx context.Context, here machineconfig.Here, report *machine.Report) {
	if !a.plan.Docker {
		a.dockerPart.set(wanted{forget: []string{a.settings.inState(machineconfig.DockerStateDir) + "/*_*"}})
		return
	}
	state, info := a.docker.look(ctx)
	report.Docker = state
	if state != machine.ReadOK {
		a.dockerPart.set(wanted{}) // 停着，没有送完的留着
		return
	}
	report.DockerLogs = info.LogsDriver
	here.DockerRoot, here.DockerSocket = info.Root, a.docker.own
	config, err := here.Docker()
	if err != nil {
		log.Error("生成不了看 Docker 的配置", "err", err)
		return
	}
	a.dockerPart.set(wanted{config: config})
}

func (a *Agent) setApps(here machineconfig.Here, report *machine.Report) {
	dir := a.settings.inState(machineconfig.AppsStateDir)
	if !a.plan.Apps {
		a.ports = ports{}
		a.apps.set(wanted{forget: []string{dir + "/*_*"}})
		return
	}
	if a.apps.state() == partFailed { // 多半是口让人占了，重新挑
		a.ports = ports{}
	}
	if a.ports == (ports{}) {
		chosen, ok := choosePorts(readPorts(dir+"/ports"), ports{a.settings.AppsHTTP, a.settings.AppsGRPC})
		if !ok {
			report.Apps = machine.ReadDenied
			a.apps.set(wanted{})
			return
		}
		a.ports = chosen
		if err := keepPorts(dir+"/ports", chosen); err != nil {
			log.Warn("没有记下开在哪两个端口", "err", err)
		}
	}
	here.AppsHTTP, here.AppsGRPC, here.Bridge = a.ports.http, a.ports.grpc, dockerBridge(a.settings.Bridge)
	config, err := here.Apps()
	if err != nil {
		log.Error("生成不了收应用的配置", "err", err)
		return
	}
	a.apps.set(wanted{config: config})
	report.AppsHTTP, report.AppsGRPC, report.AppsDocker = a.ports.http, a.ports.grpc, here.Bridge
	report.Apps = machine.ReadOK
	if a.apps.state() == partFailed {
		report.Apps = machine.ReadDenied
	}
}

// needsRerun 要不要在这台机器上再跑一次安装的命令：读不了的，再跑一次多半给得了；装的时候没有点名的文件，再跑一次才准许读；给过的权限现在用不着了，再跑一次收回去；
// 主控说的有几样这一版不认得，再跑一次换成新的一版
func (a *Agent) needsRerun(r machine.Report) bool {
	s := a.settings
	changed := s.GrantedFor != r.Revision // 脚本给权限的时候要收的还不是这些
	_, noDockerGroup := user.LookupGroup("docker")
	return r.Logs == machine.ReadDenied && changed && !s.has(grantJournal) ||
		slices.ContainsFunc(r.Files, func(f machine.FileState) bool { return f.State == machine.ReadDenied }) && changed ||
		slices.ContainsFunc(r.Files, func(f machine.FileState) bool { return f.State == machine.ReadNotAllowed }) ||
		r.Docker == machine.ReadDenied && !s.has(grantDocker) && noDockerGroup == nil ||
		s.has(grantDocker) && !a.plan.Docker ||
		len(a.plan.Unknown) > 0
}

// tell 现在怎样写在本机一份（安装脚本看），变了的报给主控。刚起来、刚换过的先等各块跑起来。返回主控知不知道现在这一份
func (a *Agent) tell(ctx context.Context, report machine.Report) bool {
	settled := report.Timers != "" && a.machine.state() == partRunning && a.dockerPart.state() != partStarting && a.apps.state() != partStarting
	if !settled && time.Since(a.settling) < settleWithin {
		return false
	}
	text := report.Encode()
	if text == a.told {
		return true
	}
	file := filepath.Join(a.settings.RuntimeDir, "report")
	if before, _ := os.ReadFile(file); !bytes.Equal(before, []byte(text)) {
		if err := writeWhole(file, text); err != nil {
			log.Warn("没有写下现在怎样", "file", file, "err", err)
		}
	}
	if err := a.master.report(ctx, text); err != nil {
		log.Debug("没有报给主控，一会儿再报", "err", err)
		return false
	}
	a.told = text
	return true
}
