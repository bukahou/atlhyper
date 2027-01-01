package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// keyValueOps 读 ConfigMap / Secret 用的同步指令：记下有没有被调到
type keyValueOps struct {
	recordingOps
	synced int
}

func (o *keyValueOps) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	o.synced++
	return &command.Result{Success: true, Output: `{}`}, nil
}

// 写操作的请求体只认规格里的字段：多出来的字段（拼错的字段名、别的接口的字段）一律 400，不下发指令
func TestOps_RejectUnknownFields(t *testing.T) {
	target := `"clusterId":"c1","namespace":"default","name":"web"`
	cases := []struct {
		name string
		pick func(*OpsHandler) http.HandlerFunc
		body string
	}{
		{"pod restart", func(h *OpsHandler) http.HandlerFunc { return h.PodRestart }, `{` + target + `}`},
		{"deployment scale", func(h *OpsHandler) http.HandlerFunc { return h.DeploymentScale }, `{` + target + `,"replicas":2}`},
		{"deployment restart", func(h *OpsHandler) http.HandlerFunc { return h.DeploymentRestart }, `{` + target + `}`},
		{"statefulset restart", func(h *OpsHandler) http.HandlerFunc { return h.StatefulSetRestart }, `{` + target + `}`},
		{"daemonset restart", func(h *OpsHandler) http.HandlerFunc { return h.DaemonSetRestart }, `{` + target + `}`},
		{"deployment image", func(h *OpsHandler) http.HandlerFunc { return h.DeploymentImage }, `{` + target + `,"container":"app","image":"nginx:1.27"}`},
		{"node cordon", func(h *OpsHandler) http.HandlerFunc { return h.NodeCordon }, `{"clusterId":"c1","name":"n1"}`},
		{"node uncordon", func(h *OpsHandler) http.HandlerFunc { return h.NodeUncordon }, `{"clusterId":"c1","name":"n1"}`},
		{"configmap data", func(h *OpsHandler) http.HandlerFunc { return h.ConfigMapData }, `{` + target + `}`},
		{"secret data", func(h *OpsHandler) http.HandlerFunc { return h.SecretData }, `{` + target + `}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops := &keyValueOps{}
			if rec := postOps(t, c.pick(NewOpsHandler(ops, nil)), c.body); rec.Code != http.StatusOK {
				t.Fatalf("合法请求：%d %s", rec.Code, rec.Body)
			}
			ops = &keyValueOps{}
			extra := strings.TrimSuffix(c.body, "}") + `,"replica":3}`
			rec := postOps(t, c.pick(NewOpsHandler(ops, nil)), extra)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("多了未知字段：%d %s", rec.Code, rec.Body)
			}
			if len(ops.created) != 0 || ops.synced != 0 {
				t.Errorf("多了未知字段不该下发指令：%d / %d", len(ops.created), ops.synced)
			}
		})
	}
}

// 请求体有上限：超过的不读完就拒绝
func TestOps_RejectOversizedBody(t *testing.T) {
	ops := &keyValueOps{}
	body := `{"clusterId":"c1","namespace":"default","name":"` + strings.Repeat("a", opsMaxBody) + `"}`
	if rec := postOps(t, NewOpsHandler(ops, nil).DeploymentRestart, body); rec.Code != http.StatusBadRequest || len(ops.created) != 0 {
		t.Errorf("请求体过大：%d，指令 %d", rec.Code, len(ops.created))
	}
}

// StatefulSet、DaemonSet 的重启与 Deployment 走同一个重启指令，只是对象类型不同（Agent 按类型改 Pod 模板上的注解）
func TestWorkloadRestart_TargetKind(t *testing.T) {
	body := `{"clusterId":"c1","namespace":"data","name":"db"}`
	for kind, pick := range map[string]func(*OpsHandler) http.HandlerFunc{
		"Deployment":  func(h *OpsHandler) http.HandlerFunc { return h.DeploymentRestart },
		"StatefulSet": func(h *OpsHandler) http.HandlerFunc { return h.StatefulSetRestart },
		"DaemonSet":   func(h *OpsHandler) http.HandlerFunc { return h.DaemonSetRestart },
	} {
		ops := &recordingOps{}
		rec := postOps(t, pick(NewOpsHandler(ops, nil)), body)
		if rec.Code != http.StatusOK || len(ops.created) != 1 {
			t.Fatalf("%s：%d %s", kind, rec.Code, rec.Body)
		}
		if c := ops.created[0]; c.Action != command.ActionRestart || c.TargetKind != kind || c.TargetNamespace != "data" || c.TargetName != "db" || c.Source != command.SourceWeb {
			t.Errorf("%s 的指令：%+v", kind, c)
		}
		if err := command.CheckTargetKind(command.ActionRestart, kind); err != nil {
			t.Errorf("%s：Agent 不接受这种对象的重启：%v", kind, err)
		}
	}
}
