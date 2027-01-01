// Package reporttest 交报告的几个工具在测试里共用的样例（程序不引用）。
package reporttest

import (
	"fmt"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// GoodReport 一份合格的报告
const GoodReport = `{
  "failureExtent": "none", "summary": "inventory-db-0 内存不够，被反复终止",
  "causes": {
    "direct": {"statement": "容器内存超限被终止", "entityKey": "data/pod/inventory-db-0", "confidence": 0.95},
    "root": {"statement": "内存上限 512Mi 不够用", "entityKey": "data/statefulset/inventory-db", "confidence": 0.8},
    "gap": ""
  },
  "confirmed": [{"statement": "它最早出问题", "basis": "比 checkout 早 1 分钟", "key": "db-first"}],
  "ruledOut": [{"statement": "不是发布引起的", "basis": "最近 24 小时没有变更", "key": "recent-deploy"}],
  "open": [],
  "proposals": [{"title": "内存上限调到 1Gi", "rationale": "按数据量估算要 800Mi", "command": "kubectl set resources ..."}]
}`

// ReportWithCauses 一份只有原因两栏不同的报告；direct、root 用 CauseJSON 写
func ReportWithCauses(direct, root, gap string) string {
	return fmt.Sprintf(`{"failureExtent": "none", "summary": "查链路的页面变慢", "causes": {"direct": %s, "root": %s, "gap": %q},
  "confirmed": [], "ruledOut": [], "open": [], "proposals": []}`, direct, root, gap)
}

// CauseJSON 一样原因：没有写是哪个实体
func CauseJSON(statement string, confidence float64) string {
	return fmt.Sprintf(`{"statement": %q, "entityKey": "", "confidence": %g}`, statement, confidence)
}

// CodeSHA 样例仓库里对到的那个提交
const CodeSHA = "3333333333333333333333333333333333333333"

// CodeColumnsJSON 交代码两栏的参数
func CodeColumnsJSON(locations, fixes string) string {
	return `{"codeLocations": [` + locations + `], "codeFixes": [` + fixes + `]}`
}

// 一处合格的代码位置与一条修改建议
const (
	GoodLocation = `{"repo": "Example-Org/Example-Repo", "revision": "", "path": "internal/checkout/api.go", "startLine": 180, "endLine": 190, "role": "error_site", "statement": "这里没判空", "basis": "调用栈第 0 帧"}`
	GoodFix      = `{"key": "nil-check", "repo": "example-org/example-repo", "path": "internal/checkout/api.go", "startLine": 188, "endLine": 188, "title": "先判空", "rationale": "空购物车时会走到这里", "suggestion": "if cart == nil {\n\treturn ErrEmptyCart\n}"}`
)

// FailingIncident 请求失败了百分之 pct 的一起事件
func FailingIncident(pct float64) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: "inc-1", HappenedJSON: aiops.HappenedRecord{Latest: &aiops.Happened{Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMErrors,
		Usual: &aiops.WorseThanUsual{Unit: aiops.UsualPercent, Now: &pct}}}}.JSON()}
}

// SandboxSnap shop-dev 里：Deployment plan-sandbox（容器 web、sidecar）、Deployment other、StatefulSet plan-sandbox-sts（容器 web）
func SandboxSnap() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "plan-sandbox", Namespace: "shop-dev"},
				Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "web"}, {Name: "sidecar"}}}},
			{Summary: cluster.DeploymentSummary{Name: "other", Namespace: "shop-dev"}},
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "plan-sandbox-sts", Namespace: "shop-dev"},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "web"}}}}},
	}
}
