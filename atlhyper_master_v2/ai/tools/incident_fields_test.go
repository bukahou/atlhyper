package tools

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"

	"github.com/google/jsonschema-go/jsonschema"
)

// fieldsInWords 说明里没写字段名、用中文说了的
var fieldsInWords = map[string]string{
	"subject": "主体", "subjectType": "主体", "phase": "阶段", "state": "阶段", "startedAt": "开始与关闭时间", "resolvedAt": "开始与关闭时间",
	"conditionName": "条件名", "ownerStatus": "处理人状态",
}

// 两个查事件的工具：结果里一起事件会带的字段（归成一组、多出来的时间花在哪、计划内、证据不足、复发过的几段……），
// 连同这几样自己的字段，说明里都写了是什么——没写的，模型只能猜
func TestIncidentTools_EveryFieldIsExplained(t *testing.T) {
	inc := aiops.Incident{ID: "inc-1", StartedAt: time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC), Source: "aiops", Recurrence: 2, CloseReason: "recovered",
		Expected: &aiops.IncidentExpected{}, Blamed: &aiops.DependencyBlame{}, EvidenceGaps: []aiops.EvidenceGap{{}},
		CoGroup: &aiops.IncidentCoGroup{Kind: model.CoGroupKindTogether, Release: &aiops.SyncedRelease{}, Shared: &aiops.SharedObject{}, Members: []aiops.IncidentLinkRef{{}}}}
	lost, byCondition := inc, inc
	lost.EndUnknown = true
	byCondition.Source, byCondition.ConditionHidden = "condition", true
	fields := map[string]bool{}
	for _, one := range []aiops.Incident{inc, lost, byCondition} {
		raw, err := json.Marshal(incidentRow(&one))
		var row map[string]any
		if err != nil || json.Unmarshal(raw, &row) != nil {
			t.Fatal(err)
		}
		for key, value := range row {
			fields[key] = true
			if list, ok := value.([]any); ok && len(list) > 0 {
				value = list[0]
			}
			if inner, ok := value.(map[string]any); ok {
				for k := range inner {
					fields[k] = true
				}
			}
		}
	}
	for _, must := range []string{"blamed", "sharePct", "coGroup", "alike", "expected", "evidenceGaps", "lastSuccessAt", "endUnknown", "activeSeconds", "peakRisk"} {
		if !fields[must] {
			t.Fatalf("这份样子里没有 %s，核对不到它", must)
		}
	}
	noLimit := func(string) func(*jsonschema.Schema) { return func(*jsonschema.Schema) {} }
	for name, description := range map[string]string{
		"get_recent_incidents": recentIncidentsTool(Deps{}, noLimit).Description(),
		"get_incident":         incidentDetailTool(Deps{}).Description(),
	} {
		for key := range fields {
			if words := fieldsInWords[key]; !strings.Contains(description, key) && (words == "" || !strings.Contains(description, words)) {
				t.Errorf("%s 的说明没讲 %s", name, key)
			}
		}
	}
}
