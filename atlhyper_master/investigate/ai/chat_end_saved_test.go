package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// 结束原因与「前面有没存上的」随最终回答存下，消息历史照样带出；以前存的回答读出来与现在一样（不带这两项）
func TestChatLoop_EndSavedWithAnswer(t *testing.T) {
	repo := &memMsgRepo{}
	old := &database.AIMessage{ID: 1, ConversationID: 7, Role: "assistant", Content: "以前的回答", CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	repo.saved = append(repo.saved, old)
	runChatEnd(t, repo, true, []*llm.Chunk{text("前半段"), finished(llm.FinishLength)})
	final := repo.saved[len(repo.saved)-1]
	if final.Content != "前半段" || final.EndReason != string(EndOutputTruncated) || final.HistoryIncomplete {
		t.Errorf("截断的回答存下结束原因：%+v", final)
	}

	repo2 := &memMsgRepo{}
	runChatEnd(t, repo2, false, []*llm.Chunk{text("集群正常"), finished(llm.FinishStop)})
	if f := repo2.saved[len(repo2.saved)-1]; f.EndReason != string(EndAnswered) || !f.HistoryIncomplete {
		t.Errorf("提问没存上：回答上记下历史不全：%+v", f)
	}

	s := &aiServiceImpl{msgRepo: repo, convRepo: memConvRepo{}}
	msgs, err := s.GetMessages(context.Background(), 0, 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	if msgs[0].End != "" || msgs[0].NotSaved {
		t.Errorf("以前的回答不带：%+v", msgs[0])
	}
	b, _ := json.Marshal(msgs[0])
	if strings.Contains(string(b), `"end"`) || strings.Contains(string(b), `"notSaved"`) {
		t.Errorf("以前的回答的 JSON 与现在一样：%s", b)
	}
	if last := msgs[len(msgs)-1]; last.End != EndOutputTruncated || last.NotSaved {
		t.Errorf("历史带出结束原因：%+v", last)
	}
}
