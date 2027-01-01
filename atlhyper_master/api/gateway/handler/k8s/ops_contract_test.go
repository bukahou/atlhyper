package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

// 写操作：下发后的响应、参数不对的响应与规格一致
func TestOpsWrites_MatchSpec(t *testing.T) {
	h := NewOpsHandler(&recordingOps{}, nil)
	target := `{"clusterId":"c1","namespace":"default","name":"web"}`
	node := `{"clusterId":"c1","name":"n1"}`
	cases := []struct {
		path   string
		handle http.HandlerFunc
		body   string
	}{
		{"/api/v2/ops/pods/restart", h.PodRestart, target},
		{"/api/v2/ops/deployments/scale", h.DeploymentScale, `{"clusterId":"c1","namespace":"default","name":"web","replicas":2}`},
		{"/api/v2/ops/deployments/restart", h.DeploymentRestart, target},
		{"/api/v2/ops/deployments/image", h.DeploymentImage, `{"clusterId":"c1","namespace":"default","name":"web","container":"app","image":"nginx:1.27"}`},
		{"/api/v2/ops/nodes/cordon", h.NodeCordon, node},
		{"/api/v2/ops/nodes/uncordon", h.NodeUncordon, node},
	}
	for _, c := range cases {
		rec := postOps(t, c.handle, c.body)
		if rec.Code != http.StatusOK {
			t.Errorf("%s：%d %s", c.path, rec.Code, rec.Body)
			continue
		}
		contract.AssertResponse(t, http.MethodPost, c.path, http.StatusOK, rec.Body.Bytes())

		bad := postOps(t, c.handle, `{"clusterId":"c1"}`)
		if bad.Code != http.StatusBadRequest {
			t.Errorf("%s 缺字段：%d", c.path, bad.Code)
			continue
		}
		contract.AssertValid(t, http.MethodPost, c.path, http.StatusBadRequest, bad.Body.Bytes())
	}
}

type offlineOps struct{ service.Ops }

func (offlineOps) CreateCommand(context.Context, *model.CreateCommandRequest) (*model.CreateCommandResponse, error) {
	return nil, fmt.Errorf("%w: c1", model.ErrClusterOffline)
}

// 集群不在线：带错误码，页面按码出提示
func TestOpsWrites_ClusterOfflineMatchesSpec(t *testing.T) {
	rec := postOps(t, NewOpsHandler(offlineOps{}, nil).PodRestart, `{"clusterId":"c1","namespace":"default","name":"web"}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/ops/pods/restart", http.StatusServiceUnavailable, rec.Body.Bytes())
	var got handler.ViewError
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Code != handler.CodeClusterOffline {
		t.Errorf("code = %q", got.Code)
	}
}

// 日志：填满时与规格一致；Agent 没接入数据源时给失败类别
func TestPodLogs_MatchesSpec(t *testing.T) {
	ops := &logsOps{result: &command.Result{Success: true, Output: "line 1\nline 2"}}
	h := NewOpsHandler(ops, nil)
	h.pods = fakePodReader{pods: logsPod()}
	rec := postOps(t, h.PodLogs, `{"clusterId":"c1","namespace":"shop","name":"web-1","tailLines":50,"previous":true,"container":"app"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/ops/pods/logs", http.StatusOK, rec.Body.Bytes())

	ops.result = &command.Result{Success: false, Code: command.CodeNotConfigured, Error: "no source"}
	fail := postOps(t, h.PodLogs, `{"clusterId":"c1","namespace":"shop","name":"web-1"}`)
	if fail.Code != http.StatusConflict {
		t.Fatalf("%d %s", fail.Code, fail.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/ops/pods/logs", http.StatusConflict, fail.Body.Bytes())
}

// ConfigMap / Secret 的键值：后端解开后交出对象，页面不再解析
func TestKeyValues_DecodedAndMatchSpec(t *testing.T) {
	body := `{"clusterId":"c1","namespace":"default","name":"cfg"}`
	cases := []struct {
		output     string
		wantStatus int
		want       map[string]string
	}{
		{`{"a":"1","b":"two"}`, http.StatusOK, map[string]string{"a": "1", "b": "two"}},
		{``, http.StatusOK, map[string]string{}},
		{`null`, http.StatusOK, map[string]string{}},
		{`not json`, http.StatusInternalServerError, nil},
	}
	for _, c := range cases {
		for path, pick := range map[string]func(*OpsHandler) http.HandlerFunc{
			"/api/v2/ops/configmaps/data": func(h *OpsHandler) http.HandlerFunc { return h.ConfigMapData },
			"/api/v2/ops/secrets/data":    func(h *OpsHandler) http.HandlerFunc { return h.SecretData },
		} {
			ops := &logsOps{result: &command.Result{Success: true, Output: c.output}}
			rec := postOps(t, pick(NewOpsHandler(ops, nil)), body)
			if rec.Code != c.wantStatus {
				t.Errorf("%s %q：%d %s", path, c.output, rec.Code, rec.Body)
				continue
			}
			if c.wantStatus != http.StatusOK {
				continue
			}
			contract.AssertValid(t, http.MethodPost, path, http.StatusOK, rec.Body.Bytes())
			var got struct {
				Data map[string]string `json:"data"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if fmt.Sprint(got.Data) != fmt.Sprint(c.want) || got.Data == nil {
				t.Errorf("%s %q：data = %v", path, c.output, got.Data)
			}
		}
	}
}
