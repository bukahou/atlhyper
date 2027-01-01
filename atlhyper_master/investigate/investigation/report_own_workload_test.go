package investigation

import (
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/model/cluster"
)

// 改的是 AtlHyper 自己的工作负载：换镜像、回到上一次的镜像、改副本数的报告退回，说明里写去哪改；重启照收
func TestReportTool_OwnWorkloadChangeRejected(t *testing.T) {
	snap := reporttest.SandboxSnap()
	snap.Deployments[0].Template.Containers[0].Envs = []cluster.EnvVar{{Name: "MASTER_JWT_SECRET", ValueFrom: "secret:one"}}
	const target = `"target": {"kind": "Deployment", "namespace": "shop-dev", "name": "plan-sandbox"}`
	for _, change := range []string{
		`{"kind": "update_image", ` + target + `, "container": "web", "image": "example.com/web:v2"}`,
		`{"kind": "rollback_image", ` + target + `, "container": "web"}`,
		`{"kind": "scale", ` + target + `, "replicas": 2}`,
	} {
		issues, err := submitWithTargets(t, &snapshotTargets{snap: snap}, change)
		is, ok := issueAt(issues, "proposals[0].change.kind")
		if !errors.Is(err, toolkit.ErrInvalidParams) || !ok || len(issues) != 1 || !strings.Contains(is.Detail, "部署清单") {
			t.Errorf("%s：要退回，写明去哪改：%v %+v", change, err, issues)
		}
	}
	if issues, err := submitWithTargets(t, &snapshotTargets{snap: snap}, `{"kind": "restart", `+target+`}`); err != nil {
		t.Errorf("重启应照收：%v %+v", err, issues)
	}
}
