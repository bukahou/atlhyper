package command

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

func profilePod(ports ...cluster.ContainerPort) *mock.PodRepository {
	return &mock.PodRepository{
		GetFn: func(context.Context, string, string) (*cluster.Pod, error) {
			return &cluster.Pod{
				Status:     cluster.PodStatus{PodIP: "10.244.1.7"},
				Containers: []cluster.PodContainerDetail{{Name: "sidecar"}, {Name: "app", Ports: ports}},
			}, nil
		},
	}
}

func captureCmd(params map[string]any) *command.Command {
	return &command.Command{ID: "cmd-prof", Action: command.ActionCaptureProfile, Source: command.SourceWeb, Namespace: "shop", Name: "checkout-1", Params: params}
}

func TestCaptureProfile(t *testing.T) {
	var gotURL string
	var gotDeadline time.Duration
	svc := &commandService{
		podRepo: profilePod(cluster.ContainerPort{Name: "http", ContainerPort: 8080}, cluster.ContainerPort{Name: "pprof", ContainerPort: 6060}),
		fetchProfile: func(ctx context.Context, url string) ([]byte, error) {
			gotURL = url
			if dl, ok := ctx.Deadline(); ok {
				gotDeadline = time.Until(dl)
			}
			return []byte("raw-pprof"), nil
		},
	}
	res := svc.Execute(context.Background(), captureCmd(map[string]any{"kind": "cpu", "seconds": float64(10)}))
	if !res.Success {
		t.Fatalf("应成功：%s", res.Error)
	}
	if gotURL != "http://10.244.1.7:6060/debug/pprof/profile?seconds=10" {
		t.Errorf("只连 Pod 自己的地址与名为 pprof 的端口：%s", gotURL)
	}
	if gotDeadline < 20*time.Second || gotDeadline > 26*time.Second {
		t.Errorf("超时 = 秒数 + 15 秒：%v", gotDeadline)
	}
	if raw, _ := base64.StdEncoding.DecodeString(res.Output); string(raw) != "raw-pprof" {
		t.Errorf("原样交回：%q", res.Output)
	}
}

func TestCaptureProfile_Refused(t *testing.T) {
	fetchCalled := false
	fetch := func(context.Context, string) ([]byte, error) { fetchCalled = true; return nil, nil }
	cases := []struct {
		name   string
		svc    *commandService
		params map[string]any
		code   string
	}{
		{"没有 pprof 端口", &commandService{podRepo: profilePod(cluster.ContainerPort{Name: "http", ContainerPort: 8080}), fetchProfile: fetch},
			map[string]any{"kind": "heap"}, command.CodeNotConfigured},
		{"种类不在名单里", &commandService{podRepo: profilePod(cluster.ContainerPort{Name: "pprof", ContainerPort: 6060}), fetchProfile: fetch},
			map[string]any{"kind": "block"}, command.CodeInvalidParams},
		{"CPU 秒数不在可选值里", &commandService{podRepo: profilePod(cluster.ContainerPort{Name: "pprof", ContainerPort: 6060}), fetchProfile: fetch},
			map[string]any{"kind": "cpu", "seconds": float64(600)}, command.CodeInvalidParams},
		{"参数里带地址也不认", &commandService{podRepo: profilePod(cluster.ContainerPort{Name: "pprof", ContainerPort: 6060}), fetchProfile: fetch},
			map[string]any{"kind": "heap", "url": "http://169.254.169.254/"}, command.CodeInvalidParams},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fetchCalled = false
			res := c.svc.Execute(context.Background(), captureCmd(c.params))
			if res.Success || res.Code != c.code || fetchCalled {
				t.Errorf("期望 %s 且没去连：%+v fetch=%v", c.code, res, fetchCalled)
			}
		})
	}
	failing := &commandService{
		podRepo:      profilePod(cluster.ContainerPort{Name: "pprof", ContainerPort: 6060}),
		fetchProfile: func(context.Context, string) ([]byte, error) { return nil, errors.New("剖析端口返回 404") },
	}
	if res := failing.Execute(context.Background(), captureCmd(map[string]any{"kind": "goroutine"})); res.Success {
		t.Error("取不到时失败")
	}
}
