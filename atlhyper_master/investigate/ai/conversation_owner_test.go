package ai

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

type fakeConvRepo struct {
	database.AIConversationRepository
	convs   map[int64]*database.AIConversation
	deleted []int64
}

func (r *fakeConvRepo) GetByID(_ context.Context, id int64) (*database.AIConversation, error) {
	return r.convs[id], nil
}
func (r *fakeConvRepo) Delete(_ context.Context, id int64) error {
	r.deleted = append(r.deleted, id)
	return nil
}

type fakeMsgRepo struct {
	database.AIMessageRepository
	msgs    map[int64][]*database.AIMessage
	deleted []int64
}

func (r *fakeMsgRepo) ListByConversation(_ context.Context, id int64) ([]*database.AIMessage, error) {
	return r.msgs[id], nil
}
func (r *fakeMsgRepo) DeleteByConversation(_ context.Context, id int64) error {
	r.deleted = append(r.deleted, id)
	return nil
}

const (
	ownerID  int64 = 1
	otherID  int64 = 2
	convOfA  int64 = 10
	missing  int64 = 99
	ownerMsg       = "owner's question"
)

func newOwnerTestService() (*aiServiceImpl, *fakeConvRepo, *fakeMsgRepo) {
	convs := &fakeConvRepo{convs: map[int64]*database.AIConversation{convOfA: {ID: convOfA, UserID: ownerID}}}
	msgs := &fakeMsgRepo{msgs: map[int64][]*database.AIMessage{convOfA: {{ConversationID: convOfA, Role: "user", Content: ownerMsg}}}}
	return &aiServiceImpl{convRepo: convs, msgRepo: msgs}, convs, msgs
}

// 会话只属于创建者：别人读、续聊、删除一律当作不存在
func TestConversation_OnlyOwnerCanRead(t *testing.T) {
	s, _, _ := newOwnerTestService()

	msgs, err := s.GetMessages(context.Background(), ownerID, convOfA, allowEverything)
	if err != nil || len(msgs) != 1 || msgs[0].Content != ownerMsg {
		t.Fatalf("创建者读自己的会话：msgs=%v err=%v", msgs, err)
	}
	for _, c := range []struct {
		user, conv int64
	}{{otherID, convOfA}, {ownerID, missing}} {
		if _, err := s.GetMessages(context.Background(), c.user, c.conv, allowEverything); !errors.Is(err, ErrConversationNotFound) {
			t.Errorf("user %d 读会话 %d：err=%v, want ErrConversationNotFound", c.user, c.conv, err)
		}
	}
}

func TestConversation_OnlyOwnerCanContinue(t *testing.T) {
	s, _, _ := newOwnerTestService()
	_, err := s.Chat(context.Background(), &ChatRequest{ConversationID: convOfA, UserID: otherID, Message: "hi"})
	if !errors.Is(err, ErrConversationNotFound) {
		t.Errorf("别人续聊：err=%v, want ErrConversationNotFound", err)
	}
}

func TestConversation_OnlyOwnerCanDelete(t *testing.T) {
	s, convs, msgs := newOwnerTestService()
	if err := s.DeleteConversation(context.Background(), otherID, convOfA); !errors.Is(err, ErrConversationNotFound) {
		t.Errorf("别人删除：err=%v, want ErrConversationNotFound", err)
	}
	if len(convs.deleted) != 0 || len(msgs.deleted) != 0 {
		t.Fatalf("别人删除不得动数据：convs=%v msgs=%v", convs.deleted, msgs.deleted)
	}
	if err := s.DeleteConversation(context.Background(), ownerID, convOfA); err != nil {
		t.Fatalf("创建者删除：%v", err)
	}
	if len(convs.deleted) != 1 || len(msgs.deleted) != 1 {
		t.Errorf("创建者删除应删掉会话与消息：convs=%v msgs=%v", convs.deleted, msgs.deleted)
	}
}

// 带图的 tool 消息：回放给模型时只按工具结果解（图被忽略），对外的消息带上图
func TestStoredFigure(t *testing.T) {
	content := `{"callId":"c1","name":"show_figure","content":"已放图","isError":false,"figure":{"kind":"series"}}`
	m := &database.AIMessage{ID: 1, Role: "tool", Content: content, Sensitivity: "S0", ViewPermission: "aiops.read"}
	decoded := decodeStoredMessage(m)
	if decoded.ToolResult == nil || decoded.ToolResult.Content != "已放图" {
		t.Fatalf("回放：%+v", decoded.ToolResult)
	}
	if msg := testToMessage(m); string(msg.Figure) != `{"kind":"series"}` {
		t.Errorf("对外消息的图：%s", msg.Figure)
	}
	if storedFigure(&database.AIMessage{Role: "tool", Content: `{"callId":"c2","content":"x"}`}) != nil {
		t.Error("没有图时为 nil")
	}
}

type fakeErrorNames map[string]string

func (f fakeErrorNames) ErrorGroupName(_ context.Context, clusterID, fp string) (string, bool) {
	n, ok := f[clusterID+"/"+fp]
	return n, ok
}

// 读回对话时，按指纹查一种错误的那一步写出这种错误的名字（在对话所在的集群里查）；查不到时写指纹的前 8 位
func TestGetMessages_ErrorStepTargetNamed(t *testing.T) {
	convs := &fakeConvRepo{convs: map[int64]*database.AIConversation{convOfA: {ID: convOfA, UserID: ownerID, ClusterID: "c1"}}}
	msgs := &fakeMsgRepo{msgs: map[int64][]*database.AIMessage{convOfA: {{ConversationID: convOfA, Role: "assistant", Content: "查",
		ToolCalls: `[{"ID":"a","Name":"query_errors","Params":"{\"action\":\"detail\",\"fingerprint\":\"01be612507c1cd57\"}"},` +
			`{"ID":"b","Name":"query_errors","Params":"{\"action\":\"detail\",\"fingerprint\":\"ffffffffffffffff\"}"}]`}}}}
	s := &aiServiceImpl{convRepo: convs, msgRepo: msgs, errorNames: fakeErrorNames{"c1/01be612507c1cd57": "shop/checkout · TimeoutError"}}
	got, err := s.GetMessages(context.Background(), ownerID, convOfA, allowEverything)
	if err != nil || len(got) != 1 || len(got[0].ToolCalls) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].ToolCalls[0].Target != "shop/checkout · TimeoutError" || got[0].ToolCalls[1].Target != "ffffffff" {
		t.Errorf("%+v", got[0].ToolCalls)
	}
}
