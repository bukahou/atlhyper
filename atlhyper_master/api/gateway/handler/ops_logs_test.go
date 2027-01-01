package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

type logsOps struct {
	service.Ops
	got    *model.CreateCommandRequest
	result *command.Result
}

func (o *logsOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.got = req
	return o.result, nil
}

type fakePodReader struct{ pods []cluster.Pod }

func (f fakePodReader) GetPods(context.Context, string, model.PodQueryOpts) ([]cluster.Pod, error) {
	return f.pods, nil
}

func logsPod() []cluster.Pod {
	return []cluster.Pod{{
		Summary: cluster.PodSummary{Name: "web-1", Namespace: "shop"},
		Containers: []cluster.PodContainerDetail{
			{Name: "linkerd-proxy", RestartCount: 0},
			{Name: "app", RestartCount: 3},
		},
	}}
}

func callLogs(t *testing.T, body string, result *command.Result) (*logsOps, int, map[string]any) {
	t.Helper()
	ops := &logsOps{result: result}
	h := NewOpsHandler(ops, nil)
	h.pods = fakePodReader{pods: logsPod()}
	rec := postOps(t, h.PodLogs, body)
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	return ops, rec.Code, got
}

func TestPodLogs_DefaultContainerAndList(t *testing.T) {
	ops, code, got := callLogs(t, `{"clusterId":"c1","namespace":"shop","name":"web-1"}`, &command.Result{Success: true, Output: "line"})
	if code != http.StatusOK {
		t.Fatalf("status %d %v", code, got)
	}
	p := ops.got.Params
	if p["container"] != "app" || p["tailLines"] != float64(200) && p["tailLines"] != int64(200) {
		t.Errorf("默认取主容器、200 行：%v", p)
	}
	data := got["data"].(map[string]any)
	if data["logs"] != "line" || data["container"] != "app" || data["previous"] != false {
		t.Errorf("响应 %v", data)
	}
	cs := data["containers"].([]any)
	if len(cs) != 2 || cs[0].(map[string]any)["name"] != "app" || cs[0].(map[string]any)["restarts"] != float64(3) {
		t.Errorf("容器清单（主容器在前，带重启次数）：%v", cs)
	}
}

func TestPodLogs_PreviousAndContainer(t *testing.T) {
	ops, code, _ := callLogs(t, `{"clusterId":"c1","namespace":"shop","name":"web-1","container":"app","tailLines":1000,"previous":true}`, &command.Result{Success: true})
	if code != http.StatusOK || ops.got.Params["previous"] != true || ops.got.Params["container"] != "app" {
		t.Errorf("上一次运行：%d %v", code, ops.got.Params)
	}
}

func TestPodLogs_Rejects(t *testing.T) {
	for name, body := range map[string]string{
		"行数超出":   `{"clusterId":"c1","namespace":"shop","name":"web-1","tailLines":5000}`,
		"不认识的字段": `{"clusterId":"c1","namespace":"shop","name":"web-1","lines":10}`,
		"没有这个容器": `{"clusterId":"c1","namespace":"shop","name":"web-1","container":"db"}`,
	} {
		ops, code, _ := callLogs(t, body, &command.Result{Success: true})
		if code != http.StatusBadRequest || ops.got != nil {
			t.Errorf("%s：%d", name, code)
		}
	}
}

// 失败按类别给状态码与 code，Agent 的原始错误不进响应
func TestPodLogs_FailureByCode(t *testing.T) {
	_, code, got := callLogs(t, `{"clusterId":"c1","namespace":"shop","name":"web-1"}`, &command.Result{Success: false, Code: command.CodeForbidden, Error: "pods \"web-1\" is forbidden: secret detail"})
	if code != http.StatusBadGateway || got["code"] != command.CodeForbidden {
		t.Errorf("%d %v", code, got)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "secret detail") {
		t.Errorf("原始错误不该出现在响应里：%s", b)
	}
}
