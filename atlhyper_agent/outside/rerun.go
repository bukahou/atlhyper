package outside

import (
	"os/user"
	"slices"

	"AtlHyper/model_v3/machine"
)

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
