package operations

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// writeRequest 一条合法的写指令（按动作给能通过校验的对象类型）
func writeRequest(action string) *model.CreateCommandRequest {
	req := &model.CreateCommandRequest{ClusterID: "test-cluster", Action: action, Source: command.SourceWeb,
		TargetKind: "Deployment", TargetNamespace: "default", TargetName: "web"}
	switch action {
	case command.ActionDelete:
		req.TargetKind = command.DeletableKind
	case command.ActionCordon, command.ActionUncordon:
		req.TargetKind, req.TargetNamespace = "Node", ""
	}
	return req
}

// 会改集群的指令：历史写不进就不入队，调用方拿到 ErrHistoryNotRecorded
func TestCreateCommand_WriteActionNotIssuedWhenHistoryFails(t *testing.T) {
	for _, action := range command.WriteActions() {
		t.Run(action, func(t *testing.T) {
			prod := &mockProducer{}
			repo := &mockCommandRepo{createErr: errors.New("disk I/O error")}
			svc := NewCommandService(prod, repo, presenceStub{"test-cluster": true})

			resp, err := svc.CreateCommand(context.Background(), writeRequest(action))
			if !errors.Is(err, model.ErrHistoryNotRecorded) || resp != nil {
				t.Fatalf("历史写不进：resp=%+v err=%v，期望 ErrHistoryNotRecorded", resp, err)
			}
			if prod.enqueuedCmd != nil {
				t.Errorf("历史写不进的写指令不应入队：%+v", prod.enqueuedCmd)
			}
			if len(repo.created) != 1 {
				t.Errorf("应先尝试写历史一次，实际 %d 次", len(repo.created))
			}
		})
	}
}

// 只读指令：历史写不进仍照常入队（维持原来的做法）
func TestCreateCommand_ReadActionStillIssuedWhenHistoryFails(t *testing.T) {
	reads := []*model.CreateCommandRequest{
		validRequest(), // get_logs，来源 web
		{ClusterID: "test-cluster", Action: command.ActionDynamic, Source: command.SourceAI, Params: map[string]any{"command": "list", "kind": "Pod"}},
		{ClusterID: "test-cluster", Action: command.ActionGetConfigMap, Source: command.SourceAI, TargetKind: "ConfigMap", TargetNamespace: "default", TargetName: "cfg"},
	}
	for _, req := range reads {
		t.Run(req.Action, func(t *testing.T) {
			prod := &mockProducer{}
			repo := &mockCommandRepo{createErr: errors.New("disk I/O error")}
			svc := NewCommandService(prod, repo, presenceStub{"test-cluster": true})

			resp, err := svc.CreateCommand(context.Background(), req)
			if err != nil || resp == nil || resp.Status != command.StatusPending {
				t.Fatalf("只读指令历史写不进仍应下发：resp=%+v err=%v", resp, err)
			}
			if prod.enqueuedCmd == nil {
				t.Error("只读指令应入队")
			}
		})
	}
}

// 历史写成了：写指令照常入队
func TestCreateCommand_WriteActionIssuedWhenHistoryWritten(t *testing.T) {
	for _, action := range command.WriteActions() {
		t.Run(action, func(t *testing.T) {
			prod := &mockProducer{}
			repo := &mockCommandRepo{}
			svc := NewCommandService(prod, repo, presenceStub{"test-cluster": true})

			resp, err := svc.CreateCommand(context.Background(), writeRequest(action))
			if err != nil || resp == nil || prod.enqueuedCmd == nil || len(repo.created) != 1 {
				t.Fatalf("历史写成后应入队：resp=%+v err=%v enqueued=%v history=%d", resp, err, prod.enqueuedCmd, len(repo.created))
			}
		})
	}
}
