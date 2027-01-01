package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

type fakePlatformReader struct{ view model.PlatformHealth }

func (f fakePlatformReader) PlatformHealth(context.Context, string) model.PlatformHealth {
	return f.view
}

// query_platform：四行写成话，不知道就是不知道；没接上时说没接上
func TestQueryPlatform(t *testing.T) {
	at := "2026-01-01T00:00:00Z"
	tool := platformTool(Deps{Platform: fakePlatformReader{model.PlatformHealth{CheckedAt: &at, FromNode: "node-1", Tone: model.ToneCrit, Rows: []model.PlatformRow{
		{Key: model.PlatformRowDiskWrite, Tone: model.ToneCrit, Text: model.NewPhrase(model.PlatformDiskSlow, map[string]any{"node": "node-1", "device": "sda", "measure": "flush", "ms": 7798.0}), Subject: "_cluster/node/node-1", IncidentID: "inc-1"},
		{Key: model.PlatformRowEtcd, Tone: model.ToneUnknown, Text: model.NewPhrase(model.PlatformEtcdForbidden, nil)},
	}}}})
	raw, err := tool.Call(t.Context(), "c1", allowAll, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var got platformForModel
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.FromNode != "node-1" || got.CheckedAt == nil || len(got.Rows) != 2 || got.Rows[0] != (platformRowForModel{What: "磁盘写入", Status: "crit", Text: "node-1 的 sda 刷写平均要 7.8 秒", Subject: "_cluster/node/node-1", IncidentID: "inc-1"}) ||
		got.Rows[1].Status != "unknown" || got.Rows[1].Text != "Station 没有权限问 API server 的健康状态" {
		t.Errorf("%s", raw)
	}
	if got.PacketDrops != nil || strings.Contains(raw, "packetDrops") {
		t.Errorf("没有采集丢包时不给这一项：%s", raw)
	}

	usual := int64(40)
	tool = platformTool(Deps{Platform: fakePlatformReader{model.PlatformHealth{Drops: &model.PlatformDrops{Tone: model.ToneOK, Lines: []model.Phrase{model.NewPhrase(model.PlatformDropsOK, nil)},
		Items: []model.PlatformDropItem{{Node: "node-1", Reason: "unsupported_protocol", Protocols: []string{"ICMPv6"}, Count: 38, Usual: &usual}}}}}})
	if raw, err = tool.Call(t.Context(), "c1", allowAll, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if want := `"packetDrops":{"status":"ok","text":"各台丢的包和平时差不多","nodes":[{"node":"node-1","reason":"协议不支持","protocols":["ICMPv6"],"count":38,"usual":40,"moreThanUsual":false}]}`; !strings.Contains(raw, want) {
		t.Errorf("得到 %s\n应有 %s", raw, want)
	}
	if _, err := platformTool(Deps{}).Call(t.Context(), "c1", allowAll, []byte(`{}`)); err == nil {
		t.Error("没接上时要说没接上")
	}
}
