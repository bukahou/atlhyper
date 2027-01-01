package notifier

import (
	"bytes"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/common/logger"
)

// 管道停止后（与队列满同一条路：没入队）事件的关联、连带、组员与处理动作的变化：每一条都记一条写明哪种、哪一起的 WARN
func TestManager_NotQueuedChangesAreLogged(t *testing.T) {
	manager, _, _ := newTestManager(t, "")
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger.Init(logger.Config{Format: "json", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })

	// 对照：管道在跑时入队成功，不记
	manager.OnIncidentLink(aiops.IncidentLink{IncidentID: "inc-1", RootIncidentID: "inc-0", Subject: "shop/deployment/api"})
	if strings.Contains(buf.String(), `"module":"Notifier"`) {
		t.Fatalf("入队了就不记：%s", buf.String())
	}

	manager.Stop()
	manager.OnIncidentLink(aiops.IncidentLink{IncidentID: "inc-1", RootIncidentID: "inc-0", Subject: "shop/deployment/api"})
	manager.OnIncidentImpacts(aiops.IncidentAffectedUpdate{IncidentID: "inc-2", EntityKeys: []string{"shop/pod/api-1"}})
	manager.OnIncidentCoGroup(aiops.IncidentCoGroupMember{IncidentID: "inc-3", GroupID: "inc-4", Subject: "shop/deployment/web"})
	manager.OnIncidentCoGroup(aiops.IncidentCoGroupMember{IncidentID: "inc-3", GroupID: "inc-4", Closed: true})
	manager.OnIncidentActivity(aiops.IncidentActivity{IncidentID: "inc-5", Kind: aiops.ActivityClaimed, Actor: "user-a"})
	var lines []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, `"level":"WARN"`) && strings.Contains(line, `"module":"Notifier"`) {
			lines = append(lines, line)
		}
	}
	want := []string{`"change":"link"`, `"change":"impacts"`, `"change":"cogroup_member"`, `"change":"cogroup_member_closed"`, `"change":"activity"`}
	if len(lines) != len(want) {
		t.Fatalf("每一条一条 WARN：%v", lines)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], w) || !strings.Contains(lines[i], `"incident":"inc-`) {
			t.Errorf("第 %d 条应写明 %s 与事件：%s", i, w, lines[i])
		}
	}
}
