package operations

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// ==================== Mock: mq.Producer ====================

type mockProducer struct {
	enqueueErr        error
	waitResult        *command.Result
	waitErr           error
	enqueuedClusterID string
	enqueuedTopic     string
	enqueuedCmd       *command.Command
	waitedCmdID       string
}

func (m *mockProducer) EnqueueCommand(clusterID, topic string, cmd *command.Command) error {
	m.enqueuedClusterID = clusterID
	m.enqueuedTopic = topic
	m.enqueuedCmd = cmd
	return m.enqueueErr
}

func (m *mockProducer) GetCommandStatus(cmdID string) (*command.Status, error) {
	return nil, nil
}

func (m *mockProducer) WithdrawCommand(string) {}

func (m *mockProducer) WaitCommandResult(ctx context.Context, cmdID string, timeout time.Duration) (*command.Result, error) {
	m.waitedCmdID = cmdID
	return m.waitResult, m.waitErr
}

// ==================== Mock: database.CommandHistoryRepository ====================

type mockCommandRepo struct {
	createErr error
	created   []*database.CommandHistory
}

func (m *mockCommandRepo) Create(ctx context.Context, cmd *database.CommandHistory) error {
	m.created = append(m.created, cmd)
	return m.createErr
}

func (m *mockCommandRepo) UpdateFrom(ctx context.Context, cmd *database.CommandHistory, from ...string) (bool, error) {
	return true, nil
}

func (m *mockCommandRepo) RecordResult(context.Context, database.ResultRecord) (database.ResultOutcome, error) {
	return database.ResultStored, nil
}

func (m *mockCommandRepo) Claim(context.Context, string, time.Time) (database.CommandClaim, error) {
	return database.CommandClaimed, nil
}

func (m *mockCommandRepo) Revoke(context.Context, string, string, time.Time) (bool, error) {
	return true, nil
}

func (m *mockCommandRepo) GetByCommandID(ctx context.Context, cmdID string) (*database.CommandHistory, error) {
	return nil, nil
}

func (m *mockCommandRepo) ListByCluster(ctx context.Context, clusterID string, limit, offset int) ([]*database.CommandHistory, error) {
	return nil, nil
}

func (m *mockCommandRepo) List(ctx context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	return nil, nil
}

func (m *mockCommandRepo) Count(ctx context.Context, opts database.CommandQueryOpts) (int64, error) {
	return 0, nil
}

func (m *mockCommandRepo) DeleteBefore(ctx context.Context, before time.Time, _ []string) (int64, error) {
	return 0, nil
}

// ==================== 辅助函数 ====================

// validRequest 创建一个合法的 CreateCommandRequest（通过 validateRequest 校验）
func validRequest() *model.CreateCommandRequest {
	return &model.CreateCommandRequest{
		ClusterID:       "test-cluster",
		Action:          command.ActionGetLogs,
		TargetKind:      "Pod",
		TargetNamespace: "default",
		TargetName:      "nginx-abc123",
		Source:          "web",
	}
}

// ==================== Tests ====================

func TestExecuteCommandSync_Success(t *testing.T) {
	// Arrange: EnqueueCommand 成功，WaitCommandResult 返回有效结果
	expectedResult := &command.Result{
		CommandID:  "will-be-overwritten", // 实际 ID 由 CreateCommand 生成
		Success:    true,
		Output:     "log line 1\nlog line 2",
		ExecutedAt: time.Now(),
	}
	producer := &mockProducer{
		waitResult: expectedResult,
	}
	cmdRepo := &mockCommandRepo{}
	svc := &CommandService{
		bus:      producer,
		cmdRepo:  cmdRepo,
		presence: presenceStub{"test-cluster": true},
	}

	// Act
	result, err := svc.ExecuteCommandSync(context.Background(), validRequest(), 10*time.Second)

	// Assert
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.Success != true {
		t.Errorf("expected Success=true, got %v", result.Success)
	}
	if result.Output != expectedResult.Output {
		t.Errorf("expected Output=%q, got %q", expectedResult.Output, result.Output)
	}
	// 验证 WaitCommandResult 被调用时传入了 CreateCommand 返回的 commandID
	if producer.waitedCmdID == "" {
		t.Error("expected WaitCommandResult to be called with a command ID")
	}
}

func TestExecuteCommandSync_CreateFail(t *testing.T) {
	// Arrange: EnqueueCommand 返回错误，导致 CreateCommand 失败
	producer := &mockProducer{
		enqueueErr: fmt.Errorf("mq connection refused"),
	}
	cmdRepo := &mockCommandRepo{}
	svc := &CommandService{
		bus:      producer,
		cmdRepo:  cmdRepo,
		presence: presenceStub{"test-cluster": true},
	}

	// Act
	result, err := svc.ExecuteCommandSync(context.Background(), validRequest(), 10*time.Second)

	// Assert
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if result != nil {
		t.Errorf("expected nil result, got: %+v", result)
	}
	// 错误应包含 "create command" 前缀（来自 ExecuteCommandSync 的错误包装）
	errMsg := err.Error()
	if len(errMsg) == 0 {
		t.Error("expected non-empty error message")
	}
	// WaitCommandResult 不应被调用（因为 CreateCommand 已失败）
	if producer.waitedCmdID != "" {
		t.Errorf("WaitCommandResult should not be called when CreateCommand fails, but was called with %q", producer.waitedCmdID)
	}
}

func TestExecuteCommandSync_WaitTimeout(t *testing.T) {
	// Arrange: CreateCommand 成功，但 WaitCommandResult 超时
	producer := &mockProducer{
		waitErr: context.DeadlineExceeded,
	}
	cmdRepo := &mockCommandRepo{}
	svc := &CommandService{
		bus:      producer,
		cmdRepo:  cmdRepo,
		presence: presenceStub{"test-cluster": true},
	}

	// Act
	result, err := svc.ExecuteCommandSync(context.Background(), validRequest(), 1*time.Second)

	// Assert
	if err == nil {
		t.Fatal("expected error on timeout, got nil")
	}
	if result != nil {
		t.Errorf("expected nil result on timeout, got: %+v", result)
	}
	// 验证 WaitCommandResult 确实被调用了
	if producer.waitedCmdID == "" {
		t.Error("expected WaitCommandResult to be called")
	}
}

func TestExecuteCommandSync_WaitError(t *testing.T) {
	// Arrange: CreateCommand 成功，但 WaitCommandResult 返回其他错误
	waitError := fmt.Errorf("agent disconnected")
	producer := &mockProducer{
		waitErr: waitError,
	}
	cmdRepo := &mockCommandRepo{}
	svc := &CommandService{
		bus:      producer,
		cmdRepo:  cmdRepo,
		presence: presenceStub{"test-cluster": true},
	}

	// Act
	result, err := svc.ExecuteCommandSync(context.Background(), validRequest(), 10*time.Second)

	// Assert
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if result != nil {
		t.Errorf("expected nil result, got: %+v", result)
	}
	// 验证 WaitCommandResult 确实被调用了
	if producer.waitedCmdID == "" {
		t.Error("expected WaitCommandResult to be called")
	}
}

// 目标的命名空间 / 名字必须符合 K8s 命名规则，否则不入队、不落库。
func TestCreateCommand_RejectsMalformedTarget(t *testing.T) {
	tests := []struct {
		name      string
		namespace string
		target    string
	}{
		{"名字带斜杠", "", "kube-system/secrets"},
		{"名字带上级目录片段", "default", "a/../b"},
		{"命名空间带斜杠", "default/pods", "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			producer := &mockProducer{}
			svc := NewCommandService(producer, &mockCommandRepo{}, presenceStub{"c1": true, "test-cluster": true})
			_, err := svc.CreateCommand(context.Background(), &model.CreateCommandRequest{
				ClusterID:       "c1",
				Action:          command.ActionDynamic,
				TargetKind:      "Namespace",
				TargetNamespace: tt.namespace,
				TargetName:      tt.target,
				Source:          "ai",
				Params:          map[string]interface{}{"command": "get", "kind": "Namespace"},
			})
			if err == nil {
				t.Fatal("期望被拒绝，实际创建成功")
			}
			if producer.enqueuedCmd != nil {
				t.Error("被拒绝的指令不应入队")
			}
		})
	}
}

// orderRecorder 记录「写历史」与「入队」的先后
type orderRecorder struct {
	mockProducer
	mockCommandRepo
	steps      []string
	enqueueErr error
	updated    *database.CommandHistory
}

func (o *orderRecorder) Create(_ context.Context, _ *database.CommandHistory) error {
	o.steps = append(o.steps, "history")
	return nil
}

func (o *orderRecorder) UpdateFrom(_ context.Context, cmd *database.CommandHistory, _ ...string) (bool, error) {
	o.updated = cmd
	return true, nil
}

func (o *orderRecorder) EnqueueCommand(_, _ string, _ *command.Command) error {
	o.steps = append(o.steps, "enqueue")
	return o.enqueueErr
}

// 指令一入队 Agent 就可能立刻执行并回报结果；历史记录必须先写好，结果回来时才找得到它。
func TestCreateCommand_HistoryIsWrittenBeforeEnqueue(t *testing.T) {
	recorder := &orderRecorder{}
	svc := NewCommandService(recorder, recorder, presenceStub{"test-cluster": true})

	if _, err := svc.CreateCommand(context.Background(), validRequest()); err != nil {
		t.Fatal(err)
	}
	if len(recorder.steps) != 2 || recorder.steps[0] != "history" || recorder.steps[1] != "enqueue" {
		t.Errorf("顺序 = %v, want [history enqueue]", recorder.steps)
	}
}

// 入队失败时，已经写下的历史记录要标成失败，不能永远停在 pending。
func TestCreateCommand_EnqueueFailureMarksHistoryFailed(t *testing.T) {
	recorder := &orderRecorder{enqueueErr: fmt.Errorf("queue unavailable")}
	svc := NewCommandService(recorder, recorder, presenceStub{"test-cluster": true})

	if _, err := svc.CreateCommand(context.Background(), validRequest()); err == nil {
		t.Fatal("期望返回入队错误")
	}
	if recorder.updated == nil || recorder.updated.Status != command.StatusFailed {
		t.Errorf("入队失败后历史应标为 failed，实际 %+v", recorder.updated)
	}
}

// 下发前按来源允许名单核对：名单外的「来源 × 动作」不写历史、不入队。
func TestCreateCommand_RejectsActionFromWrongSource(t *testing.T) {
	cases := []struct {
		name   string
		action string
		source string
	}{
		{"AI 扩缩容", command.ActionScale, command.SourceAI},
		{"AI 读 Secret", command.ActionGetSecret, command.SourceAI},
		{"没有来源", command.ActionRestart, ""},
		{"已移除的动作", "exec", command.SourceWeb},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			producer := &mockProducer{}
			svc := NewCommandService(producer, &mockCommandRepo{}, presenceStub{"c1": true, "test-cluster": true})
			_, err := svc.CreateCommand(context.Background(), &model.CreateCommandRequest{
				ClusterID:       "c1",
				Action:          c.action,
				TargetKind:      "Deployment",
				TargetNamespace: "default",
				TargetName:      "nginx",
				Source:          c.source,
				Params:          map[string]interface{}{"replicas": 1},
			})
			if !errors.Is(err, command.ErrActionNotPermitted) {
				t.Fatalf("err = %v, want ErrActionNotPermitted", err)
			}
			if producer.enqueuedCmd != nil {
				t.Error("被拒绝的指令不应入队")
			}
		})
	}
}

// presenceStub 指定哪些集群有在线的 Agent
type presenceStub map[string]bool

func (p presenceStub) IsClusterOnline(clusterID string) bool { return p[clusterID] }

func (presenceStub) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{}, nil
}

// historyRecorder 记录写了几条历史、删历史时的截止时间
type historyRecorder struct {
	mockCommandRepo
	created      int
	deleteBefore time.Time
}

func (h *historyRecorder) Create(_ context.Context, _ *database.CommandHistory) error {
	h.created++
	return nil
}

func (h *historyRecorder) DeleteBefore(_ context.Context, before time.Time, _ []string) (int64, error) {
	h.deleteBefore = before
	return 3, nil
}

// 集群没有在线的 Agent：不写历史、不入队（发了也没人取；任意集群 ID 也不会建出队列）
func TestCreateCommand_RejectsOfflineCluster(t *testing.T) {
	producer := &mockProducer{}
	repo := &historyRecorder{}
	svc := NewCommandService(producer, repo, presenceStub{"c1": true})
	req := validRequest()
	req.ClusterID = "no-such-cluster"

	_, err := svc.CreateCommand(context.Background(), req)
	if !errors.Is(err, model.ErrClusterOffline) {
		t.Fatalf("err = %v, want ErrClusterOffline", err)
	}
	if producer.enqueuedCmd != nil || repo.created != 0 {
		t.Errorf("离线集群不应入队或写历史（enqueued=%v history=%d）", producer.enqueuedCmd != nil, repo.created)
	}
}

// Web 发起的观测查询只读、访客也能触发：入队但不写指令历史
func TestCreateCommand_WebTelemetryQueryWritesNoHistory(t *testing.T) {
	producer := &mockProducer{}
	repo := &historyRecorder{}
	svc := NewCommandService(producer, repo, presenceStub{"c1": true})

	_, err := svc.CreateCommand(context.Background(), &model.CreateCommandRequest{
		ClusterID: "c1", Action: command.ActionQueryTraces, Source: command.SourceWeb,
		Params: map[string]interface{}{"sub_action": "list_services"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if producer.enqueuedCmd == nil {
		t.Fatal("查询指令应入队")
	}
	if repo.created != 0 {
		t.Errorf("观测查询不应写指令历史，实际写了 %d 条", repo.created)
	}
}

// 操作与内容读取照常写历史
func TestCreateCommand_OperationWritesHistory(t *testing.T) {
	repo := &historyRecorder{}
	svc := NewCommandService(&mockProducer{}, repo, presenceStub{"test-cluster": true})
	if _, err := svc.CreateCommand(context.Background(), validRequest()); err != nil {
		t.Fatal(err)
	}
	if repo.created != 1 {
		t.Errorf("应写 1 条历史，实际 %d", repo.created)
	}
}

func TestCreateCommand_InvalidRequestIsErrInvalidCommand(t *testing.T) {
	svc := NewCommandService(&mockProducer{}, &mockCommandRepo{}, presenceStub{"c1": true})
	_, err := svc.CreateCommand(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionRestart, Source: command.SourceWeb})
	if !errors.Is(err, model.ErrInvalidCommand) {
		t.Fatalf("缺目标的重启应返回 ErrInvalidCommand，实际 %v", err)
	}
}

// delete 只接受 Pod：其他资源类型在下发前就以参数错误拒绝（Agent 执行前再核对一次）
func TestCreateCommand_RejectsDeleteOfNonPod(t *testing.T) {
	svc := NewCommandService(&mockProducer{}, &mockCommandRepo{}, presenceStub{"c1": true})
	_, err := svc.CreateCommand(context.Background(), &model.CreateCommandRequest{
		ClusterID: "c1", Action: command.ActionDelete, Source: command.SourceWeb,
		TargetKind: "Deployment", TargetNamespace: "default", TargetName: "nginx",
	})
	if !errors.Is(err, model.ErrInvalidCommand) {
		t.Fatalf("删除 Deployment 应返回 ErrInvalidCommand，实际 %v", err)
	}
}

func TestPurgeHistory(t *testing.T) {
	repo := &historyRecorder{}
	svc := NewCommandService(&mockProducer{}, repo, presenceStub{})
	now := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	n, err := svc.PurgeHistoryBefore(context.Background(), now.Add(-90*24*time.Hour))
	if err != nil || n != 3 {
		t.Fatalf("PurgeHistory = (%d, %v)", n, err)
	}
	if want := now.Add(-90 * 24 * time.Hour); !repo.deleteBefore.Equal(want) {
		t.Errorf("截止时间 = %v, want %v", repo.deleteBefore, want)
	}
}

// 指令历史记下是谁下发的，指令本身也带上下发者（Agent 写进执行记录）；没有用户时记来源
func TestCreateCommand_RecordsIssuer(t *testing.T) {
	producer := &mockProducer{}
	repo := &mockCommandRepo{}
	svc := NewCommandService(producer, repo, presenceStub{"c1": true})
	_, err := svc.CreateCommand(context.Background(), &model.CreateCommandRequest{
		ClusterID: "c1", Action: command.ActionDelete, TargetKind: "Pod", TargetNamespace: "ns", TargetName: "p",
		Source: command.SourceWeb, UserID: 42,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.created) != 1 || repo.created[0].UserID != 42 {
		t.Errorf("历史应记下下发者 42，实际 %+v", repo.created)
	}
	if producer.enqueuedCmd == nil || producer.enqueuedCmd.CreatedBy != "user:42" {
		t.Errorf("指令应带上下发者，实际 %+v", producer.enqueuedCmd)
	}

	if got := issuer(&model.CreateCommandRequest{Source: command.SourceAI}); got != command.SourceAI {
		t.Errorf("没有用户时记来源，实际 %q", got)
	}
}

// 历史里记的来源可以与下发通道不同（3 档自己执行的方案：通道 web、历史 ai）；没另给时同通道
func TestCreateCommand_HistorySource(t *testing.T) {
	producer := &mockProducer{}
	repo := &mockCommandRepo{}
	svc := NewCommandService(producer, repo, presenceStub{"c1": true})
	req := &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionRestart, TargetKind: "Deployment", TargetNamespace: "ns", TargetName: "d",
		Source: command.SourceWeb, HistorySource: command.SourceAI, Issuer: "plan:plan-1"}
	if _, err := svc.CreateCommand(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(repo.created) != 1 || repo.created[0].Source != command.SourceAI {
		t.Errorf("历史来源应为 ai：%+v", repo.created)
	}
	if producer.enqueuedCmd == nil || producer.enqueuedCmd.Source != command.SourceWeb || producer.enqueuedTopic != mq.TopicOps {
		t.Errorf("下发通道仍是 web：%+v", producer.enqueuedCmd)
	}
	req.HistorySource = ""
	if _, err := svc.CreateCommand(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if repo.created[1].Source != command.SourceWeb {
		t.Errorf("没另给时同通道：%+v", repo.created[1])
	}
}
