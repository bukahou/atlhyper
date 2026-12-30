package outside

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

// 要不要人再跑一次命令：再跑一次给得了的才说；脚本已经照这一份给过、还是读不了的，不叫人白跑
func TestNeedsRerun(t *testing.T) {
	denied := []machine.FileState{{Path: "/a", State: machine.ReadOK}, {Path: "/b", State: machine.ReadDenied}}
	_, noDockerGroup := user.LookupGroup("docker")
	for name, tc := range map[string]struct {
		settings Settings
		plan     machine.Plan
		report   machine.Report
		want     bool
	}{
		"都读得了":              {Settings{GrantedFor: "r0"}, machine.Plan{}, machine.Report{Logs: machine.ReadOK}, false},
		"系统日志后来才选":          {Settings{GrantedFor: "r0"}, machine.Plan{}, machine.Report{Logs: machine.ReadDenied}, true},
		"系统日志给过了还是读不了":      {Settings{GrantedFor: "r0", Granted: []string{grantJournal}}, machine.Plan{}, machine.Report{Logs: machine.ReadDenied}, false},
		"没有 journalctl":     {Settings{GrantedFor: "r0"}, machine.Plan{}, machine.Report{Logs: machine.ReadMissing}, false},
		"文件后来才加，读不了":        {Settings{GrantedFor: "r0"}, machine.Plan{}, machine.Report{Files: denied}, true},
		"文件给过了还是读不了":        {Settings{GrantedFor: "r1"}, machine.Plan{}, machine.Report{Files: denied}, false},
		"Docker 后来才选，或后来才装": {Settings{GrantedFor: "r1"}, machine.Plan{Docker: true}, machine.Report{Docker: machine.ReadDenied}, noDockerGroup == nil},
		"Docker 不看了，权限还在":   {Settings{GrantedFor: "r0", Granted: []string{grantDocker}}, machine.Plan{}, machine.Report{}, true},
		"Docker 没有在跑":       {Settings{GrantedFor: "r1", Granted: []string{grantDocker}}, machine.Plan{Docker: true}, machine.Report{Docker: machine.ReadMissing}, false},
		"主控说的有不认得的":         {Settings{GrantedFor: "r1"}, machine.Plan{Unknown: []string{"kafka"}}, machine.Report{}, true},
	} {
		tc.report.Revision = "r1"
		if got := (&Agent{settings: tc.settings, plan: tc.plan}).needsRerun(tc.report); got != tc.want {
			t.Errorf("%s：%v", name, got)
		}
	}
}

// 点名的文件：没有、读得了、不让看分得开；目录进不去的也说不让看，不说没有
func TestLookAtFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 什么都读得到")
	}
	root := t.TempDir()
	for file, mode := range map[string]os.FileMode{"open.log": 0o644, "secret.log": 0, "mixed/a.log": 0o644, "mixed/b c.log": 0, "spaces in/x.log": 0o644, "locked/x.log": 0o644, "apps/one/logs/a.log": 0o644, "apps/two/logs/a.log": 0o644} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	lock := func(mode os.FileMode) {
		if err := os.Chmod(filepath.Join(root, "locked"), mode); err != nil {
			t.Fatal(err)
		}
	}
	lock(0)
	defer lock(0o755)
	for pattern, want := range map[string]machine.ReadState{
		"open.log": machine.ReadOK, "secret.log": machine.ReadDenied, "mixed/*.log": machine.ReadDenied, "mixed/a*": machine.ReadOK, "spaces in/*.log": machine.ReadOK, "apps/*/logs/*.log": machine.ReadOK,
		"later/*.log": machine.ReadMissing, "none.log": machine.ReadMissing, "mixed": machine.ReadMissing, "locked/x.log": machine.ReadDenied, "locked/*.log": machine.ReadDenied, "*/x.log": machine.ReadDenied,
	} {
		if got := lookAtFile(root + "/" + pattern); got != want {
			t.Errorf("%s：%s，要 %s", pattern, got, want)
		}
	}
}

// 主控比机器新：不认得的跳过、报上去要人来换新的，认得的照样收；
// 不收应用、不看 Docker 了，存着的删掉，开过的端口记着
func TestRun_NewerMasterAndLeavingThingsOut(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff})
	m.extra = "kafka=true\nlogs=errors\n"
	s := testSettings(t, m)
	apps, docker, own := s.inState(machineconfig.AppsStateDir), s.inState(machineconfig.DockerStateDir), s.inState(machineconfig.StateDir)
	keep, drop := []string{apps + "/ports", own + "/exporter_otlp_http__metrics", own + "/receiver_journald_"}, []string{apps + "/exporter_otlp_http_traces_traces", docker + "/receiver_file_log_docker"}
	for _, file := range append(append([]string{}, keep...), drop...) {
		content := ""
		if strings.HasSuffix(file, "ports") {
			content = "14318 14317\n"
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start(t, s)
	m.reported(t, "revision=r1", "rerun=true")
	eventually(t, 20*time.Second, func() error {
		if len(m.got("node_load1")) == 0 {
			return fmt.Errorf("有不认得的就整个不收了")
		}
		for _, file := range drop {
			if _, err := os.Stat(file); err == nil {
				return fmt.Errorf("%s 还在", file)
			}
		}
		return nil
	})
	for _, file := range keep { // 系统日志那一级不认得，不等于不收了：读到哪了留着
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s 没了", file)
		}
	}
}
