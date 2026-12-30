package outside

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

const (
	// updaterSilentAfter 请求写好之后，负责换的那个服务这么久没有动静就算它没有起来。拷一百多 MB 到很慢的盘上也用不了这么久
	updaterSilentAfter = 3 * time.Minute
	// downloadTries、downloadAgain 下载不下来、下来的对不上时，一共试几次、隔多久：主控正在换版时会有一阵两样东西对不上
	downloadTries = 3
	downloadAgain = 30 * time.Second
	// downloadWithin 一次下载最多多久：约 30 MB
	downloadWithin = 10 * time.Minute
)

// updates 主控说要换一版时，没有特权的这一边做的：下载、放好、写请求，再看有 root 的那一段（replace）怎样了，报给主控。
// 换上之后跑着的是新的那一版，由它接着看：到哪一步了记在盘上
type updates struct {
	places   replace.Places
	keys     agentrelease.Keys
	mode     machine.Updater
	version  string // 跑着的这一版
	built    time.Time
	master   *master
	again    time.Duration
	silent   time.Duration
	file     string // 到哪一步了记在哪
	attempt  attempt
	fetching chan machine.UpdateReason // 正在下载；没有为 nil
	stop     context.CancelFunc
	quiet    time.Time // 从什么时候起没有动静
	before   string    // 起来以后第一次问到的「上一次收到指标是什么时候」；还没有问到为空
	proven   bool
}

// attempt 主控要的那一次
type attempt struct {
	machine.UpdateReport
	handed  bool  // 请求写了：等有 root 的那一段做完，主控改了主意也不管
	outcome int64 // 写请求之前，它上一次的结果是什么时候的；不一样了就是这一次的
}

func newUpdates(s Settings, m *master) *updates {
	mode := s.Updater
	if mode != machine.UpdaterReady && mode != machine.UpdaterOff {
		mode = machine.UpdaterMissing
	}
	u := &updates{places: replace.Places{Programs: s.Programs, State: s.inState(machineconfig.StateDir), Runtime: s.RuntimeDir}, keys: agentrelease.TrustedKeys(), mode: mode,
		version: buildinfo.Version(), built: buildinfo.Built(), master: m, again: downloadAgain, silent: updaterSilentAfter, quiet: time.Now()}
	u.file = filepath.Join(u.places.State, "update")
	content, err := os.ReadFile(u.file)
	if err == nil {
		u.attempt = parseAttempt(string(content))
	}
	return u
}

func (a attempt) encode() string {
	return a.Encode() + "\n" + strconv.FormatBool(a.handed) + " " + strconv.FormatInt(a.outcome, 10) + "\n"
}

// parseAttempt 读不懂的当成没有：主控还要换的话会从头来
func parseAttempt(text string) attempt {
	first, second, _ := strings.Cut(strings.TrimSuffix(text, "\n"), "\n")
	report, ok := machine.ParseUpdateReport(first)
	handed, at, _ := strings.Cut(second, " ")
	outcome, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil {
		return attempt{}
	}
	return attempt{UpdateReport: report, handed: handed == "true", outcome: outcome}
}

// look 主控现在要的是 want（空的 = 没有要换）；返回要报给主控的
func (u *updates) look(ctx context.Context, want string) machine.UpdateReport {
	u.follow(want)
	switch u.attempt.Phase {
	case machine.UpdateDownloading:
		u.download(ctx)
	case machine.UpdateReplacing:
		u.outcome()
	}
	return u.attempt.UpdateReport
}

// follow 换成主控现在要的那一次。做完了的留着：主控没有收到的话还要再报
func (u *updates) follow(want string) {
	if want == u.attempt.ID || u.attempt.handed && u.attempt.Phase == machine.UpdateReplacing {
		return
	}
	if u.attempt.Phase == machine.UpdateDownloading || u.attempt.Phase == machine.UpdateReplacing {
		log.Info("主控不要换了", "update", u.attempt.ID)
		u.clean()
		u.become(attempt{})
	}
	if want != "" && u.mode == machine.UpdaterReady {
		log.Info("主控要换一版", "update", want)
		u.become(attempt{UpdateReport: machine.UpdateReport{ID: want, Phase: machine.UpdateDownloading}})
	}
}

func (u *updates) become(a attempt) {
	u.attempt = a
	if err := writeSynced(u.file, a.encode()); err != nil {
		log.Warn("没有记下更新到哪一步了", "err", err)
	}
}

func (u *updates) download(ctx context.Context) {
	if u.fetching == nil {
		ctx, stop := context.WithCancel(ctx)
		done := make(chan machine.UpdateReason, 1)
		u.fetching, u.stop = done, stop
		go func() { done <- u.fetch(ctx) }()
		return
	}
	select {
	case reason := <-u.fetching:
		u.stop()
		u.fetching = nil
		if reason != "" {
			u.finish(reason)
			return
		}
		u.become(attempt{UpdateReport: machine.UpdateReport{ID: u.attempt.ID, Phase: machine.UpdateReplacing}})
	default:
	}
}

// handOver 下载好了，写请求。told = 主控已经知道这台机器要换了；主控连不上、Station 不在收时先等着：换上了也证明不了自己
func (u *updates) handOver(ctx context.Context, told bool) {
	if u.attempt.Phase != machine.UpdateReplacing || u.attempt.handed || !told {
		return
	}
	if status, err := u.master.status(ctx); err != nil || status["station"] != "true" {
		return
	}
	a := u.attempt
	a.handed = true
	if last, err := replace.ReadRecord(u.places.Outcome()); err == nil {
		a.outcome = last.At.UnixNano()
	}
	u.become(a)
	u.quiet = time.Now()
	if err := os.WriteFile(u.places.Request(), nil, 0o644); err != nil {
		log.Error("请求写不下来", "err", err)
		u.finish(machine.ReasonUpdaterSilent)
	}
}

// outcome 有 root 的那一段怎样了
func (u *updates) outcome() {
	if !u.attempt.handed {
		return
	}
	if record, err := replace.ReadRecord(u.places.Outcome()); err == nil && record.At.UnixNano() != u.attempt.outcome {
		if record.Result == replace.ResultOK {
			u.finish("")
		} else {
			u.finish(record.Reason)
		}
		return
	}
	if _, err := os.Lstat(u.places.Trying()); err == nil {
		u.quiet = time.Now()
	} else if time.Since(u.quiet) > u.silent {
		u.finish(machine.ReasonUpdaterSilent)
	}
}

// finish 做完了；reason 为空 = 换上了
func (u *updates) finish(reason machine.UpdateReason) {
	phase := machine.UpdateDone
	if reason != "" {
		phase = machine.UpdateFailed
		log.Warn("没有换成", "update", u.attempt.ID, "reason", reason)
	}
	u.clean()
	u.become(attempt{UpdateReport: machine.UpdateReport{ID: u.attempt.ID, Phase: phase, Reason: reason}})
}

func (u *updates) clean() {
	if u.fetching != nil {
		u.stop()
		<-u.fetching
		u.fetching = nil
	}
	for _, file := range []string{u.places.Request(), u.places.DownloadedProgram(), u.places.DownloadedRelease()} {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Warn("下载的没有删掉", "file", file, "err", err)
		}
	}
}

// prove 刚换上的这一版说自己成了：连得上主控，起来以后读到过这台机器的指标，主控也又收下了一批。
// 停掉的那一版送完手里的才退出，之后收到的就是这一版送的。reading = 读到过、那一块在跑
func (u *updates) prove(ctx context.Context, reading bool) {
	if u.proven || !reading {
		return
	}
	if trying, err := replace.ReadRecord(u.places.Trying()); err != nil || trying.Result != replace.ResultTrying || trying.Version != u.version {
		return
	}
	status, err := u.master.status(ctx)
	received := status["metrics"]
	switch {
	case err != nil, received == "":
	case u.before == "":
		u.before = received
	case received != u.before && received != "never":
		if err := writeWhole(u.places.Healthy(), u.version+"\n"); err != nil {
			log.Error("没有写下自己成了", "err", err)
			return
		}
		u.proven = true
	}
}

// writeSynced 同 writeWhole，另等它真的记在盘上：断电之后要接得上
func writeSynced(file, content string) error {
	f, err := os.OpenFile(file+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}
