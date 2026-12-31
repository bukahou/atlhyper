package outside

import (
	"context"
	"path/filepath"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/namedfiles"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/atlhyper_agent/sight"
)

// usualDockerRoot Docker 平时把东西放在哪：问不到时（停着、还没有装）按它给
const usualDockerRoot = "/var/lib/docker"

// staysAtLeast 刚起来的这一阵，看不到的先不管：开机时换来换去的多，不反复重新起来
const staysAtLeast = 30 * time.Second

// Narrow 把自己关进只看得到该看的样子里。成了会重新跑一次，所以在做别的事之前叫
func Narrow(ctx context.Context, s Settings) sight.View {
	if thisSystem().ownOnly { // Mac 上没有这一层
		return sight.View{}
	}
	// 读不了名单时一个都不给；Run 里会说
	allowed, _ := namedfiles.ReadList(s.NamedFiles)
	_, docker := newDockerGate(s.Docker, "").look(ctx)
	return sight.Narrow(s.seen(allowed, docker.Root))
}

// seen 照安装时给的设置，要看哪里。⛔ 不照自己记在盘上的、主控说的：程序被人控制之后，改了它们再重新起来，就看得到更多了
func (s Settings) seen(allowed []namedfiles.Allowed, dockerRoot string) []sight.Place {
	if dockerRoot == "" {
		dockerRoot = usualDockerRoot
	}
	return sight.OfMachine(sight.Machine{
		State:   []string{s.inState(machineconfig.StateDir), s.inState(machineconfig.DockerStateDir), s.inState(machineconfig.AppsStateDir)},
		Runtime: s.RuntimeDir, Programs: s.Programs, Runs: s.Runs, LogFile: s.LogFile, List: s.NamedFiles, Files: allowed, Disks: readset.MachineDisks, Docker: filepath.Clean(dockerRoot),
	})
}

// outOfSight 起来以后才有的、换成了另一个的，现在看不到；没有的为空
func (a *Agent) outOfSight() string {
	if !a.view.Closed || time.Since(a.began) < staysAtLeast {
		return ""
	}
	return a.view.Stale(a.settings.seen(a.allowed, a.docker.root()))
}
