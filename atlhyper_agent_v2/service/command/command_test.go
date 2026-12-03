package command

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// =============================================================================
// TestExecute_Scale
// =============================================================================

func TestExecute_Scale_Success(t *testing.T) {
	var calledNs, calledName string
	var calledReplicas int32

	genericRepo := &mock.GenericRepository{
		ScaleWorkloadFn: func(ctx context.Context, kind, namespace, name string, replicas int32) error {
			calledNs = namespace
			calledName = name
			calledReplicas = replicas
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-scale-1",
		Action:    command.ActionScale,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
		Params:    map[string]any{"replicas": float64(3)},
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledNs != "default" {
		t.Errorf("expected namespace 'default', got '%s'", calledNs)
	}
	if calledName != "nginx" {
		t.Errorf("expected name 'nginx', got '%s'", calledName)
	}
	if calledReplicas != 3 {
		t.Errorf("expected replicas 3, got %d", calledReplicas)
	}
}

func TestExecute_Scale_InvalidParams(t *testing.T) {
	genericRepo := &mock.GenericRepository{
		ScaleWorkloadFn: func(ctx context.Context, kind, namespace, name string, replicas int32) error {
			// replicas will be 0 (zero value) since "invalid" can't parse to int32
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	// Params that can't be marshaled properly -- use a channel which json.Marshal can't handle
	cmd := &command.Command{
		ID:     "cmd-scale-2",
		Action: command.ActionScale,
		Kind:   "Deployment",
		Source: command.SourceWeb,
		Params: map[string]any{"replicas": make(chan int)},
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for invalid params")
	}
}

func TestExecute_Scale_RepoError(t *testing.T) {
	genericRepo := &mock.GenericRepository{
		ScaleWorkloadFn: func(ctx context.Context, kind, namespace, name string, replicas int32) error {
			return fmt.Errorf("deployment not found")
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-scale-3",
		Action:    command.ActionScale,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
		Params:    map[string]any{"replicas": float64(3)},
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for repo error")
	}
	if !strings.Contains(result.Error, "deployment not found") {
		t.Errorf("expected error to contain 'deployment not found', got '%s'", result.Error)
	}
}

// =============================================================================
// TestExecute_Restart
// =============================================================================

func TestExecute_Restart_Success(t *testing.T) {
	var calledNs, calledName string

	genericRepo := &mock.GenericRepository{
		RestartWorkloadFn: func(ctx context.Context, kind, namespace, name string) error {
			calledNs = namespace
			calledName = name
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-restart-1",
		Action:    command.ActionRestart,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "production",
		Name:      "api-server",
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledNs != "production" {
		t.Errorf("expected namespace 'production', got '%s'", calledNs)
	}
	if calledName != "api-server" {
		t.Errorf("expected name 'api-server', got '%s'", calledName)
	}
}

// =============================================================================
// TestExecute_UpdateImage
// =============================================================================

func TestExecute_UpdateImage_Success(t *testing.T) {
	var calledContainer, calledImage string

	genericRepo := &mock.GenericRepository{
		UpdateWorkloadImageFn: func(ctx context.Context, kind, namespace, name, container, image string) error {
			calledContainer = container
			calledImage = image
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-update-1",
		Action:    command.ActionUpdateImage,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
		Params:    map[string]any{"container": "web", "image": "nginx:latest"},
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledContainer != "web" {
		t.Errorf("expected container 'web', got '%s'", calledContainer)
	}
	if calledImage != "nginx:latest" {
		t.Errorf("expected image 'nginx:latest', got '%s'", calledImage)
	}
}

func TestExecute_UpdateImage_MissingImage(t *testing.T) {
	genericRepo := &mock.GenericRepository{}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-update-2",
		Action:    command.ActionUpdateImage,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
		Params:    map[string]any{"container": "web"},
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for missing image")
	}
	if !strings.Contains(result.Error, "image is required") {
		t.Errorf("expected error to contain 'image is required', got '%s'", result.Error)
	}
}

// =============================================================================
// TestExecute_GetLogs
// =============================================================================

func TestExecute_GetLogs_Success(t *testing.T) {
	var calledOpts model.LogOptions

	podRepo := &mock.PodRepository{
		GetFn: func(ctx context.Context, namespace, name string) (*cluster.Pod, error) {
			return &cluster.Pod{
				Containers: []cluster.PodContainerDetail{
					{Name: "app"},
				},
			}, nil
		},
		GetLogsFn: func(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error) {
			calledOpts = opts
			return "line1\nline2\nline3", nil
		},
	}

	svc := &commandService{
		podRepo:     podRepo,
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:        "cmd-logs-1",
		Action:    command.ActionGetLogs,
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx-pod",
		Params:    map[string]any{"container": "app", "tailLines": float64(50)},
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if !strings.Contains(result.Output, "line1") {
		t.Errorf("expected output to contain 'line1', got '%s'", result.Output)
	}
	if calledOpts.Container != "app" {
		t.Errorf("expected container 'app', got '%s'", calledOpts.Container)
	}
	if calledOpts.TailLines != 50 {
		t.Errorf("expected tailLines 50, got %d", calledOpts.TailLines)
	}
}

func TestExecute_GetLogs_AutoSelectContainer(t *testing.T) {
	var calledOpts model.LogOptions

	podRepo := &mock.PodRepository{
		GetFn: func(ctx context.Context, namespace, name string) (*cluster.Pod, error) {
			return &cluster.Pod{
				Containers: []cluster.PodContainerDetail{
					{Name: "app"},
					{Name: "linkerd-proxy"},
				},
			}, nil
		},
		GetLogsFn: func(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error) {
			calledOpts = opts
			return "auto-selected logs", nil
		},
	}

	svc := &commandService{
		podRepo:     podRepo,
		genericRepo: &mock.GenericRepository{},
	}

	// Container empty -- should auto-select "app" (non-sidecar)
	cmd := &command.Command{
		ID:        "cmd-logs-2",
		Action:    command.ActionGetLogs,
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx-pod",
		Params:    map[string]any{},
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledOpts.Container != "app" {
		t.Errorf("expected auto-selected container 'app', got '%s'", calledOpts.Container)
	}
}

func TestExecute_GetLogs_TailLinesClamp(t *testing.T) {
	tests := []struct {
		name         string
		inputTail    float64
		expectedTail int64
	}{
		{"ZeroDefaults100", 0, 100},
		{"NegativeDefaults100", -1, 100},
		{"Over1000ClampedTo1000", 5000, 1000},
		{"NormalValueKept", 500, 500},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calledOpts model.LogOptions

			podRepo := &mock.PodRepository{
				GetFn: func(ctx context.Context, namespace, name string) (*cluster.Pod, error) {
					return &cluster.Pod{
						Containers: []cluster.PodContainerDetail{{Name: "app"}},
					}, nil
				},
				GetLogsFn: func(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error) {
					calledOpts = opts
					return "logs", nil
				},
			}

			svc := &commandService{
				podRepo:     podRepo,
				genericRepo: &mock.GenericRepository{},
			}

			cmd := &command.Command{
				ID:        "cmd-logs-clamp",
				Action:    command.ActionGetLogs,
				Source:    command.SourceWeb,
				Namespace: "default",
				Name:      "nginx-pod",
				Params:    map[string]any{"tailLines": tc.inputTail},
			}

			result := svc.Execute(context.Background(), cmd)

			if !result.Success {
				t.Fatalf("expected success, got error: %s", result.Error)
			}
			if calledOpts.TailLines != tc.expectedTail {
				t.Errorf("expected tailLines %d, got %d", tc.expectedTail, calledOpts.TailLines)
			}
		})
	}
}

func TestExecute_GetLogs_FallbackToSidecar(t *testing.T) {
	var calledOpts model.LogOptions

	podRepo := &mock.PodRepository{
		GetFn: func(ctx context.Context, namespace, name string) (*cluster.Pod, error) {
			return &cluster.Pod{
				Containers: []cluster.PodContainerDetail{
					{Name: "linkerd-proxy"},
				},
			}, nil
		},
		GetLogsFn: func(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error) {
			calledOpts = opts
			return "sidecar logs", nil
		},
	}

	svc := &commandService{
		podRepo:     podRepo,
		genericRepo: &mock.GenericRepository{},
	}

	// Pod only has sidecar containers, should fallback to first container
	cmd := &command.Command{
		ID:        "cmd-logs-fallback",
		Action:    command.ActionGetLogs,
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "proxy-pod",
		Params:    map[string]any{},
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledOpts.Container != "linkerd-proxy" {
		t.Errorf("expected fallback container 'linkerd-proxy', got '%s'", calledOpts.Container)
	}
}

// =============================================================================
// TestExecute_Dynamic
// =============================================================================

func TestExecute_Dynamic_AISource_SummarizeList(t *testing.T) {
	genericRepo := &mock.GenericRepository{
		ExecuteFn: func(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
			return &model.DynamicResponse{
				StatusCode: 200,
				Body:       []byte(`{"kind":"PodList","items":[{"metadata":{"name":"nginx","namespace":"default","creationTimestamp":"2025-01-01T00:00:00Z"},"status":{"phase":"Running","containerStatuses":[]}}]}`),
			}, nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-dynamic-ai",
		Action:    command.ActionDynamic,
		Namespace: "default",
		Source:    "ai",
		Params: map[string]any{
			"command": "list",
			"kind":    "Pod",
		},
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	// AI source + list -> summarizeList produces table format with "Pod (N):"
	if !strings.Contains(result.Output, "Pod (1):") {
		t.Errorf("expected summarized table with 'Pod (1):', got '%s'", result.Output)
	}
	if !strings.Contains(result.Output, "nginx") {
		t.Errorf("expected output to contain 'nginx', got '%s'", result.Output)
	}
}

func TestExecute_Dynamic_HTTP4xxError(t *testing.T) {
	genericRepo := &mock.GenericRepository{
		ExecuteFn: func(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
			return &model.DynamicResponse{
				StatusCode: 404,
				Body:       []byte(`{"message":"not found"}`),
			}, nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-dynamic-404",
		Action:    command.ActionDynamic,
		Source:    command.SourceAI,
		Namespace: "default",
		Params: map[string]any{
			"command": "get",
			"kind":    "Pod",
		},
		Name: "nonexistent",
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for HTTP 404")
	}
	if !strings.Contains(result.Error, "404") {
		t.Errorf("expected error to contain '404', got '%s'", result.Error)
	}
}

func TestExecute_Dynamic_MissingCommand(t *testing.T) {
	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:        "cmd-dynamic-nocommand",
		Action:    command.ActionDynamic,
		Source:    command.SourceAI,
		Namespace: "default",
		Params: map[string]any{
			"kind": "Pod",
		},
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for missing command")
	}
	if !strings.Contains(result.Error, "command is required") {
		t.Errorf("expected error to contain 'command is required', got '%s'", result.Error)
	}
}

func TestExecute_Dynamic_MissingKind(t *testing.T) {
	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:        "cmd-dynamic-nokind",
		Action:    command.ActionDynamic,
		Source:    command.SourceAI,
		Namespace: "default",
		Params: map[string]any{
			"command": "list",
		},
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for missing kind")
	}
	if !strings.Contains(result.Error, "kind is required") {
		t.Errorf("expected error to contain 'kind is required', got '%s'", result.Error)
	}
}

// =============================================================================
// TestExecute_Delete
// =============================================================================

func TestExecute_Delete_Pod(t *testing.T) {
	var deletePodCalled bool

	genericRepo := &mock.GenericRepository{
		DeletePodFn: func(ctx context.Context, namespace, name string, opts model.DeleteOptions) error {
			deletePodCalled = true
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:        "cmd-delete-pod",
		Action:    command.ActionDelete,
		Source:    command.SourceWeb,
		Kind:      "Pod",
		Namespace: "default",
		Name:      "nginx-pod",
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if !deletePodCalled {
		t.Error("expected DeletePodFn to be called for Pod kind")
	}
}

// delete 只实现了删 Pod：其他资源类型直接拒绝，⛔ 不调用任何删除
func TestExecute_Delete_RejectsNonPodKind(t *testing.T) {
	var deletePodCalled bool
	genericRepo := &mock.GenericRepository{
		DeletePodFn: func(ctx context.Context, namespace, name string, opts model.DeleteOptions) error {
			deletePodCalled = true
			return nil
		},
	}
	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}
	cmd := &command.Command{
		ID:        "cmd-delete-deploy",
		Action:    command.ActionDelete,
		Source:    command.SourceWeb,
		Kind:      "Deployment",
		Namespace: "default",
		Name:      "nginx",
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("删除 Deployment 应失败")
	}
	if !strings.Contains(result.Error, "Deployment") {
		t.Errorf("错误应指出资源类型，实际 %q", result.Error)
	}
	if deletePodCalled {
		t.Error("不应调用 DeletePod")
	}
}

// =============================================================================
// TestExecute_Cordon_Uncordon
// =============================================================================

func TestExecute_Cordon_Success(t *testing.T) {
	var calledName string

	genericRepo := &mock.GenericRepository{
		CordonNodeFn: func(ctx context.Context, name string) error {
			calledName = name
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:     "cmd-cordon-1",
		Action: command.ActionCordon,
		Source: command.SourceWeb,
		Name:   "node-1",
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledName != "node-1" {
		t.Errorf("expected node name 'node-1', got '%s'", calledName)
	}
}

func TestExecute_Uncordon_Success(t *testing.T) {
	var calledName string

	genericRepo := &mock.GenericRepository{
		UncordonNodeFn: func(ctx context.Context, name string) error {
			calledName = name
			return nil
		},
	}

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: genericRepo,
	}

	cmd := &command.Command{
		ID:     "cmd-uncordon-1",
		Action: command.ActionUncordon,
		Source: command.SourceWeb,
		Name:   "node-2",
	}

	result := svc.Execute(context.Background(), cmd)

	if !result.Success {
		t.Fatalf("expected success, got error: %s", result.Error)
	}
	if calledName != "node-2" {
		t.Errorf("expected node name 'node-2', got '%s'", calledName)
	}
}

// =============================================================================
// TestExecute_UnknownAction
// =============================================================================

func TestExecute_UnknownAction(t *testing.T) {
	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:     "cmd-unknown",
		Action: "unknown",
	}

	result := svc.Execute(context.Background(), cmd)

	if result.Success {
		t.Fatal("expected failure for unknown action")
	}
	if !strings.Contains(result.Error, "未知动作") {
		t.Errorf("expected error to contain '未知动作', got '%s'", result.Error)
	}
}

// =============================================================================
// TestExecute_ResultFormat
// =============================================================================

func TestExecute_ResultFormat_CommandID(t *testing.T) {
	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:        "cmd-format-123",
		Action:    command.ActionRestart,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
	}

	result := svc.Execute(context.Background(), cmd)

	if result.CommandID != "cmd-format-123" {
		t.Errorf("expected CommandID 'cmd-format-123', got '%s'", result.CommandID)
	}
}

func TestExecute_ResultFormat_ExecTime(t *testing.T) {
	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:        "cmd-format-time",
		Action:    command.ActionRestart,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
	}

	result := svc.Execute(context.Background(), cmd)

	if result.ExecTime <= 0 {
		t.Errorf("expected ExecTime > 0, got %v", result.ExecTime)
	}
}

func TestExecute_ResultFormat_ExecutedAt(t *testing.T) {
	before := time.Now()

	svc := &commandService{
		podRepo:     &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{},
	}

	cmd := &command.Command{
		ID:        "cmd-format-at",
		Action:    command.ActionRestart,
		Kind:      "Deployment",
		Source:    command.SourceWeb,
		Namespace: "default",
		Name:      "nginx",
	}

	result := svc.Execute(context.Background(), cmd)

	after := time.Now()

	if result.ExecutedAt.Before(before) || result.ExecutedAt.After(after) {
		t.Errorf("expected ExecutedAt between %v and %v, got %v", before, after, result.ExecutedAt)
	}
}

// =============================================================================
// 目标命名校验
// =============================================================================

// 命名空间 / 名字不符合 K8s 命名规则的指令不执行，任何下游都不应被调用。
func TestExecute_RejectsMalformedTarget(t *testing.T) {
	tests := []struct {
		name      string
		action    string
		namespace string
		target    string
		params    map[string]any
	}{
		{"dynamic：名字带斜杠", command.ActionDynamic, "", "kube-system/secrets",
			map[string]any{"command": "get", "kind": "Namespace"}},
		{"dynamic：名字带上级目录片段", command.ActionDynamic, "default", "a/../../nodes",
			map[string]any{"command": "get", "kind": "Pod"}},
		{"dynamic：命名空间带斜杠", command.ActionDynamic, "default/secrets", "",
			map[string]any{"command": "list", "kind": "Pod"}},
		{"get_logs：名字带斜杠", command.ActionGetLogs, "default", "a/b", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			svc := &commandService{
				podRepo: &mock.PodRepository{},
				genericRepo: &mock.GenericRepository{
					ExecuteFn: func(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error) {
						called = true
						return &model.DynamicResponse{StatusCode: 200, Body: []byte(`{}`)}, nil
					},
				},
			}
			result := svc.Execute(context.Background(), &command.Command{
				ID:        "cmd-malformed",
				Action:    tt.action,
				Namespace: tt.namespace,
				Name:      tt.target,
				Source:    "ai",
				Params:    tt.params,
			})
			if result.Success {
				t.Errorf("期望被拒绝，实际执行成功: %s", result.Output)
			}
			if called {
				t.Error("被拒绝的指令不应到达下游")
			}
		})
	}
}

// 扩缩容没带副本数：不执行（缺字段不能当成 0，把服务缩到零）
func TestExecute_Scale_MissingReplicasNotExecuted(t *testing.T) {
	called := false
	svc := &commandService{
		podRepo: &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{
			ScaleWorkloadFn: func(ctx context.Context, kind, namespace, name string, replicas int32) error {
				called = true
				return nil
			},
		},
	}
	result := svc.Execute(context.Background(), &command.Command{
		ID: "cmd-scale-missing", Action: command.ActionScale, Kind: "Deployment", Source: command.SourceWeb,
		Namespace: "default", Name: "nginx", Params: map[string]any{},
	})
	if called || result.Success {
		t.Fatalf("缺副本数的扩缩容不应执行（called=%v success=%v）", called, result.Success)
	}
	if !strings.Contains(result.Error, "replicas is required") {
		t.Errorf("错误应说明缺副本数，实际 %q", result.Error)
	}
}

// 镜像引用不合法：不执行
func TestExecute_UpdateImage_InvalidReferenceNotExecuted(t *testing.T) {
	called := false
	svc := &commandService{
		podRepo: &mock.PodRepository{},
		genericRepo: &mock.GenericRepository{
			UpdateWorkloadImageFn: func(ctx context.Context, kind, namespace, name, container, image string) error {
				called = true
				return nil
			},
		},
	}
	result := svc.Execute(context.Background(), &command.Command{
		ID: "cmd-img-bad", Action: command.ActionUpdateImage, Source: command.SourceWeb,
		Namespace: "default", Name: "nginx",
		Params: map[string]any{"container": "app", "image": `nginx","securityContext":{"privileged":true}`},
	})
	if called || result.Success {
		t.Fatalf("不合法的镜像引用不应执行（called=%v success=%v）", called, result.Success)
	}
}

// set_resources：参数校验通过才改；不合格的（未知资源项、写错的数量）不执行
func TestExecute_SetResources(t *testing.T) {
	var got struct {
		container       string
		requests, limit map[string]string
	}
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		SetWorkloadResourcesFn: func(_ context.Context, _, _, _, container string, requests, limits map[string]string) error {
			got.container, got.requests, got.limit = container, requests, limits
			return nil
		},
	}}
	run := func(params map[string]any) *command.Result {
		return svc.Execute(context.Background(), &command.Command{ID: "c1", Action: command.ActionSetResources, Kind: "Deployment", Source: command.SourceWeb, Namespace: "data", Name: "db", Params: params})
	}
	if r := run(map[string]any{"container": "postgres", "limits": map[string]any{"memory": "1Gi"}}); !r.Success {
		t.Fatalf("应成功：%s", r.Error)
	}
	if got.container != "postgres" || got.limit["memory"] != "1Gi" || got.requests != nil {
		t.Errorf("下到仓库的参数：%+v", got)
	}
	for name, params := range map[string]map[string]any{
		"未知资源项": {"container": "postgres", "limits": map[string]any{"ephemeral-storage": "1Gi"}},
		"数量写错":  {"container": "postgres", "limits": map[string]any{"memory": "lots"}},
		"什么都不改": {"container": "postgres"},
		"缺容器":   {"limits": map[string]any{"memory": "1Gi"}},
		"非正的数量": {"container": "postgres", "requests": map[string]any{"cpu": "0"}},
	} {
		if r := run(params); r.Success {
			t.Errorf("%s：不该执行", name)
		}
	}
}

// 写动作只对三种工作负载做（按指令里的类型改对应的对象）；DaemonSet 扩缩、别的类型由执行方拒绝
func TestExecute_WriteActionKinds(t *testing.T) {
	var gotKind string
	called := false
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		RestartWorkloadFn: func(_ context.Context, kind, _, _ string) error { called, gotKind = true, kind; return nil },
		ScaleWorkloadFn:   func(context.Context, string, string, string, int32) error { called = true; return nil },
	}}
	result := svc.Execute(context.Background(), &command.Command{ID: "c1", Action: command.ActionRestart, Kind: "StatefulSet", Source: command.SourceWeb, Namespace: "data", Name: "db"})
	if !called || !result.Success || gotKind != "StatefulSet" {
		t.Errorf("StatefulSet 能重启，按指令里的类型改：kind=%q %+v", gotKind, result)
	}
	for name, cmd := range map[string]*command.Command{
		"DaemonSet 扩缩": {ID: "c2", Action: command.ActionScale, Kind: "DaemonSet", Source: command.SourceWeb, Namespace: "kube-system", Name: "agent", Params: map[string]any{"replicas": float64(2)}},
		"Pod 重启":       {ID: "c3", Action: command.ActionRestart, Kind: "Pod", Source: command.SourceWeb, Namespace: "data", Name: "db-0"},
	} {
		called = false
		result := svc.Execute(context.Background(), cmd)
		if called || result.Success || result.Code != command.CodeRejected {
			t.Errorf("%s 应拒绝：called=%v %+v", name, called, result)
		}
	}
}

// 写动作的参数多出不认识的键：拒绝，不悄悄丢掉
func TestExecute_WriteActionRejectsUnknownParams(t *testing.T) {
	called := false
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		ScaleWorkloadFn: func(context.Context, string, string, string, int32) error { called = true; return nil },
	}}
	result := svc.Execute(context.Background(), &command.Command{ID: "c1", Action: command.ActionScale, Kind: "Deployment", Source: command.SourceWeb, Namespace: "data", Name: "db",
		Params: map[string]any{"replicas": float64(2), "force": true}})
	if called || result.Success {
		t.Errorf("多出的参数应拒绝：called=%v %+v", called, result)
	}
}
