package investigation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

func withChange(change string) string {
	return strings.Replace(reporttest.GoodReport, `"command": "kubectl set resources ..."`, `"change": `+change, 1)
}

// 改动不合格：各处一次列全、中文、带上交的值，常见写错给出 K8s 的写法（模型改一次就能交上）
func TestReportTool_ChangeRejectionsListAllInChinese(t *testing.T) {
	raw := withChange(`{"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "shop-dev", "name": "plan-sandbox"},
		"requests": {"cpu": "", "memory": "32 Mi"}, "limits": {"memory": "64MiB", "cpu": "0"}}`)
	_, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(raw))
	issues := toolkit.Issues(err)
	byField := map[string]toolkit.ParamIssue{}
	for _, is := range issues {
		byField[is.Field] = is
		if is.Category != toolkit.IssueInvalidValue || is.Section != SectionChange {
			t.Errorf("%s：类别 %s、栏 %s", is.Field, is.Category, is.Section)
		}
	}
	for _, f := range []string{"container", "requests.cpu", "requests.memory", "limits.cpu", "limits.memory"} {
		if _, ok := byField["proposals[0].change."+f]; !ok {
			t.Errorf("要报 %s：%+v", f, issues)
		}
	}
	if len(issues) != 5 {
		t.Errorf("一共 5 处：%+v", issues)
	}
	for f, want := range map[string][]string{
		"limits.memory":   {`写成 "64MiB"`, "K8s 的写法是 64Mi"},
		"requests.memory": {`写成 "32 Mi"`, "K8s 的写法是 32Mi"},
		"requests.cpu":    {"不改的项不要写"},
		"limits.cpu":      {`写成 "0"`, "大于 0"},
		"container":       {"container"},
	} {
		d := byField["proposals[0].change."+f].Detail
		for _, w := range want {
			if !strings.Contains(d, w) {
				t.Errorf("%s 的说明 %q 里要有 %q", f, d, w)
			}
		}
	}
	if v := byField["proposals[0].change.limits.memory"].Value; v != "64MiB" {
		t.Errorf("被退回的值：%q", v)
	}
	for _, english := range []string{"invalid quantity", "is required", "must be positive"} {
		if strings.Contains(err.Error(), english) {
			t.Errorf("退回的话不再用英文校验原文（%s）：%v", english, err)
		}
	}
}

// 每一类问题都有中文说法（新加类别时这里先红）
func TestDescribeChangeProblem_EveryCodeHasChinese(t *testing.T) {
	change := &model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "web"},
		Requests: map[string]string{"memory": "128Mi"}, Limits: map[string]string{"memory": "64Mi"}}
	for _, code := range append(append([]string{}, command.ProblemCodes...), model.ChangeProblemCodes...) {
		d := describeChangeProblem(change, command.Problem{Field: "limits.memory", Code: code, Key: "memory", Value: "64Mi", Err: errors.New("ENGLISH FALLBACK")})
		if d == "" || strings.Contains(d, "ENGLISH FALLBACK") {
			t.Errorf("%s 没有中文说法：%q", code, d)
		}
	}
	d := describeChangeProblem(change, command.Problem{Field: "limits.memory", Code: command.ProblemLimitBelowRequest, Key: "memory", Value: "64Mi"})
	if !strings.Contains(d, `"128Mi"`) || !strings.Contains(d, `"64Mi"`) {
		t.Errorf("上限低于申请要写出两边的值：%q", d)
	}
}

// 字数、条数、把握这些退回也带上属于哪一栏（页面按栏说哪里不合格）
func TestReportTool_IssuesCarrySection(t *testing.T) {
	raw := strings.Replace(reporttest.GoodReport, `"basis": "比 checkout 早 1 分钟"`, `"basis": ""`, 1)
	raw = strings.Replace(raw, `"confidence": 0.8`, `"confidence": 3`, 1)
	raw = strings.Replace(raw, `"summary": "inventory-db-0 内存不够，被反复终止"`, `"summary": ""`, 1)
	_, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(raw))
	got := map[string]string{}
	for _, is := range toolkit.Issues(err) {
		got[is.Field] = is.Section
	}
	want := map[string]string{"summary": SectionSummary, "confirmed[0].basis": SectionConfirmed, "causes.root.confidence": SectionRootCause}
	for f, s := range want {
		if got[f] != s {
			t.Errorf("%s 的栏：%q，要 %q（全部：%v）", f, got[f], s, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("各处：%v", got)
	}
}

// 常见的写错改成 K8s 的写法；改不出来就不给
func TestQuantityHint(t *testing.T) {
	for _, c := range []struct{ key, in, want string }{
		{"memory", "64MiB", "64Mi"},
		{"memory", "64 Mi", "64Mi"},
		{"memory", "64mb", "64Mi"},
		{"memory", "1 GB", "1Gi"},
		{"cpu", "500 m", "500m"},
		{"cpu", "0.5 cores", "0.5"},
		{"memory", "lots", ""},
		{"memory", "", ""},
	} {
		if got := quantityHint(c.key, c.in); got != c.want {
			t.Errorf("%s %q → %q，要 %q", c.key, c.in, got, c.want)
		}
	}
}
