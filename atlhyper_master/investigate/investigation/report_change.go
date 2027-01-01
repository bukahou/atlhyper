// atlhyper_master_v2/aiops/enricher/report_change.go
// 交报告时改动一栏的退回说明：按改动不合格的各处（model.PlanChange.Problems，与执行前同一套规则）写成中文，
// 一次列全、带上交的值，常见写错给出 K8s 的写法，让模型改一次就能交上
package investigation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/truncate"
	"AtlHyper/model/command"
)

// maxSubmittedChange 调查步骤里交上去的一条改动最多几个字符
const maxSubmittedChange = 1000

// SubmittedChanges 交报告的参数里各条建议的 change（原样 JSON 压成一行、限长；只取改动，⛔ 不带结论与依据的正文）。
// 参数不是合法 JSON 时为空数组
func SubmittedChanges(params string) []model.InvestigationSubmittedChange {
	out := []model.InvestigationSubmittedChange{}
	var p struct {
		Proposals []struct {
			Change json.RawMessage `json:"change"`
		} `json:"proposals"`
	}
	if json.Unmarshal([]byte(params), &p) != nil {
		return out
	}
	for i, pr := range p.Proposals {
		raw := bytes.TrimSpace(pr.Change)
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			continue
		}
		var compact bytes.Buffer
		if json.Compact(&compact, raw) != nil {
			continue
		}
		out = append(out, model.InvestigationSubmittedChange{Proposal: i, Change: truncate.Runes(compact.String(), maxSubmittedChange, "…")})
	}
	return out
}

// changeIssues 一条建议里的改动不合格的各处（prefix 是这条改动在报告里的位置，如 proposals[0].change）
func changeIssues(prefix string, c *model.PlanChange) []toolkit.ParamIssue {
	var out []toolkit.ParamIssue
	for _, p := range c.Problems() {
		field := prefix
		if p.Field != "" {
			field += "." + p.Field
		}
		out = append(out, toolkit.ParamIssue{Field: field, Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: toolkit.ClipValue(p.Value), Detail: describeChangeProblem(c, p)})
	}
	return out
}

// requiredHints 缺了的项该写什么（按改动里的位置）
var requiredHints = map[string]string{
	"image":            "update_image 要写新镜像（如 nginx:1.27）",
	"replicas":         "scale 要写改成几个副本",
	"target.namespace": "要写对象所在的命名空间",
	"target.name":      "要写对象自己的名字",
}

// nameRules 名字的 K8s 规则（按改动里的位置）
var nameRules = map[string]string{
	"container":        "只能用小写字母、数字和 -，以字母或数字开头和结尾，不超过 63 个字符",
	"target.namespace": "只能用小写字母、数字和 -，以字母或数字开头和结尾，不超过 63 个字符",
	"target.name":      "只能用小写字母、数字、- 和 .，以字母或数字开头和结尾；只写对象自己的名字，命名空间写在 target.namespace",
}

// quantityRules 数量的写法（按资源项）
var quantityRules = map[string]string{
	"memory": "内存写数字加 Ki / Mi / Gi，中间不留空格，如 64Mi、1Gi",
	"cpu":    "CPU 写核数或带 m 的毫核，如 0.5、500m",
}

// describeChangeProblem 改动不合格的一处 → 给模型（也给人）看的中文说明；值经 ClipValue 限长
func describeChangeProblem(c *model.PlanChange, p command.Problem) string {
	v := toolkit.ClipValue(p.Value)
	switch p.Code {
	case command.ProblemRequired:
		if p.Field == "container" {
			return fmt.Sprintf("没写：%s 要在 container 里写容器名（与对象里的容器名一致）", c.Kind)
		}
		if hint, ok := requiredHints[p.Field]; ok {
			return "没写：" + hint
		}
		return "没写：这一项要写"
	case command.ProblemInvalidName:
		rule, ok := nameRules[p.Field]
		if !ok {
			rule = nameRules["container"]
		}
		return fmt.Sprintf("写成 %q，不合 K8s 的命名规则：%s", v, rule)
	case command.ProblemInvalidImage:
		return fmt.Sprintf("写成 %q，不是合法的镜像引用：写成「仓库/名字:标签」，名字用小写、不带空格（如 nginx:1.27、registry.example.com/team/app:v1.2）", v)
	case command.ProblemOutOfRange:
		return fmt.Sprintf("写成 %s，要在 0 到 %d 之间", v, command.MaxScaleReplicas)
	case command.ProblemNothingToChange:
		return `requests 与 limits 都没写：至少写一项要改的（如 limits 里 memory 写 "64Mi"）`
	case command.ProblemUnknownResource:
		return "只能改 cpu 与 memory，这一项去掉"
	case command.ProblemInvalidQuantity:
		if strings.TrimSpace(p.Value) == "" {
			return "是空的：不改的项不要写这个键（requests、limits 里只写要改的项）"
		}
		msg := fmt.Sprintf("写成 %q，不是 K8s 的数量写法", v)
		if hint := quantityHint(p.Key, p.Value); hint != "" {
			msg += "；K8s 的写法是 " + hint
		}
		if rule, ok := quantityRules[p.Key]; ok {
			msg += "（" + rule + "）"
		}
		return msg
	case command.ProblemNotPositive:
		return fmt.Sprintf("写成 %q，要大于 0；不改的项不要写这个键", v)
	case command.ProblemLimitBelowRequest:
		return fmt.Sprintf("写成 %q，低于这次一起交的 requests.%s（%q）：上限不能低于申请，调高上限或不改申请", v, p.Key, toolkit.ClipValue(c.Requests[p.Key]))
	case model.ChangeProblemTargetKind:
		if !slices.Contains(model.PlanTargetKinds, p.Value) {
			return fmt.Sprintf("写成 %q，只能是 %s（大小写照写）", v, strings.Join(model.PlanTargetKinds, "、"))
		}
		return fmt.Sprintf("写成 %q：%s 只能对 %s 做", v, c.Kind, strings.Join(model.ChangeTargetKinds(c.Kind), "、"))
	case model.ChangeProblemUnknownKind:
		return fmt.Sprintf("写成 %q，只能是 %s", v, strings.Join(model.ReportChangeKinds, "、"))
	case model.ChangeProblemNotForKind:
		if c.Kind == model.ChangeRollbackImage {
			return "rollback_image 只写 container，不写 image、replicas、requests、limits（镜像按版本历史定）"
		}
		return "不写 service、pod、profileKind、seconds"
	case model.ChangeProblemProfileKind:
		return fmt.Sprintf("写成 %q，只能是 %s", v, strings.Join(command.ProfileKinds, "、"))
	}
	if p.Err != nil {
		return p.Err.Error()
	}
	return "不合格"
}

// 常见的单位写法 → K8s 的写法（只用来给提示；校验规则不变）
var (
	memoryUnits = map[string]string{
		"k": "Ki", "kb": "Ki", "ki": "Ki", "kib": "Ki",
		"m": "Mi", "mb": "Mi", "mi": "Mi", "mib": "Mi",
		"g": "Gi", "gb": "Gi", "gi": "Gi", "gib": "Gi",
		"t": "Ti", "tb": "Ti", "ti": "Ti", "tib": "Ti",
	}
	cpuUnits = map[string]string{
		"m": "m", "mcpu": "m", "millicore": "m", "millicores": "m",
		"core": "", "cores": "", "cpu": "", "cpus": "", "vcpu": "", "vcpus": "",
	}
)

// quantityHint 写错的数量按常见写法改成 K8s 的写法（去掉空格、MiB → Mi、0.5 cores → 0.5）；改出来仍解析不了或没变就返回空串
func quantityHint(key, value string) string {
	s := strings.Join(strings.Fields(value), "")
	i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	num, unit := s, ""
	if i >= 0 {
		num, unit = s[:i], s[i:]
	}
	if num == "" {
		return ""
	}
	units := cpuUnits
	if key == "memory" {
		units = memoryUnits
	}
	if u, ok := units[strings.ToLower(unit)]; ok {
		unit = u
	}
	out := num + unit
	if out == value {
		return ""
	}
	if _, err := resource.ParseQuantity(out); err != nil {
		return ""
	}
	return out
}
