package machine

import (
	"errors"
	"strings"
)

// 机器与主控之间的地址，都带着那台机器的令牌。安装脚本里写着同样的
const (
	IngestPath     = "/ingest"                    // 机器自己的指标与日志；后面接 /v1/metrics、/v1/logs
	IngestAppsPath = IngestPath + "/apps"         // 机器上的应用送来的
	PlanPath       = IngestPath + "/v1/plan"      // 收什么（Plan）
	ReportPath     = IngestPath + "/v1/installed" // 机器上现在怎样（Report）
	StatusPath     = IngestPath + "/v1/status"    // 令牌是哪一台的、Station 在不在取、什么时候收到过
)

// 系统日志收到哪一级
const (
	LogsWarning = "warning" // 警告以上
	LogsAll     = "all"
	LogsOff     = "off"
)

// Plan 一台机器上收什么：主控说的，安装脚本据此给权限，机器上的 Agent 照着收。指标与脚本一直收，不在里面。
//
// 写成几行「键=值」：安装脚本也要读。两边可能不是同一版：以后只加键，认不得的跳过、说出来，⛔ 不因此整份不要
type Plan struct {
	Revision string // 这一份的指纹，机器报回来时带着
	Logs     string
	Docker   bool
	Apps     bool
	// NoPrograms 不读每个程序用了多少。没有说就是读：以前的主控不会说，没有改过的也不写
	NoPrograms bool
	Files      []string
	Program    string // 主控带着的 Agent 是哪一版；没有带着的为空
	// Update 要这台机器上的 Agent 换成主控带着的那一版：这一次更新的编号，没有要换为空。只写给说得出自己能换的（Report.Updater）
	Update string

	// Unknown 读的时候认不得的几样（键，或「logs=认不得的值」）：主控比机器上的程序新。认得的照样收
	Unknown []string
}

// Encode 写成几行
func (p Plan) Encode() string {
	var b strings.Builder
	b.WriteString("revision=" + p.Revision + "\nlogs=" + p.Logs + "\n")
	if p.Docker {
		b.WriteString("docker=true\n")
	}
	if p.Apps {
		b.WriteString("apps=true\n")
	}
	if p.NoPrograms {
		b.WriteString("programs=off\n")
	}
	for _, f := range p.Files {
		b.WriteString("file=" + f + "\n")
	}
	if p.Program != "" {
		b.WriteString("program=" + p.Program + "\n")
	}
	if p.Update != "" {
		b.WriteString("update=" + p.Update + "\n")
	}
	return b.String()
}

var errPlan = errors.New("主控说的「收什么」读不懂")

// ParsePlan 读回来。没有指纹的不是一份 Plan（别的什么东西答的）
func ParsePlan(text string) (Plan, error) {
	p := Plan{Logs: LogsOff}
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		switch key {
		case "":
		case "revision":
			p.Revision = value
		case "logs":
			if value == LogsWarning || value == LogsAll || value == LogsOff {
				p.Logs = value
			} else {
				p.Unknown = append(p.Unknown, key+"="+value)
			}
		case "docker":
			p.Docker = value == "true"
		case "apps":
			p.Apps = value == "true"
		case "programs":
			if p.NoPrograms = value == "off"; !p.NoPrograms {
				p.Unknown = append(p.Unknown, key+"="+value)
			}
		case "file":
			p.Files = append(p.Files, value)
		case "program":
			p.Program = value
		case "update":
			if IsUpdateID(value) {
				p.Update = value
			} else {
				p.Unknown = append(p.Unknown, key)
			}
		default:
			p.Unknown = append(p.Unknown, key)
		}
	}
	if p.Revision == "" {
		return Plan{}, errPlan
	}
	return p, nil
}
