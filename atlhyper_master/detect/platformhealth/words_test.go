package platformhealth

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

var webEntry = regexp.MustCompile(`(?m)^\s*"(platform\.[a-z_.]+)": "([^"]*)",$`)

func webWords(t *testing.T, lang string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile("../../../atlhyper_web/src/i18n/locales/ui-platform-" + lang + ".ts")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range webEntry.FindAllStringSubmatch(string(raw), -1) {
		out[m[1]] = m[2]
	}
	return out
}

var placeholder = regexp.MustCompile(`\{[a-z]+\}`)

// 每个说法代码都写得成话；中文与页面逐条相同，日文同一组代码、同一组参数
func TestRowWords_SameAsPage(t *testing.T) {
	zh, ja := webWords(t, "zh"), webWords(t, "ja")
	codes := model.PlatformCodes()
	if len(rowWords) != len(codes) || len(zh) != len(codes) || len(ja) != len(codes) {
		t.Errorf("代码 %d 个、后端 %d 句、中文 %d 句、日文 %d 句", len(codes), len(rowWords), len(zh), len(ja))
	}
	for _, code := range codes {
		if rowWords[code] == "" || rowWords[code] != zh[code] {
			t.Errorf("%s：后端「%s」、页面「%s」", code, rowWords[code], zh[code])
		}
		a, b := placeholder.FindAllString(zh[code], -1), placeholder.FindAllString(ja[code], -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s：中文的参数 %v、日文 %v", code, a, b)
		}
	}
}

// 参数里的几个词，与页面的中文相同
func TestParamWords_SameAsPage(t *testing.T) {
	raw, err := os.ReadFile("../../../atlhyper_web/src/i18n/locales/ui-platform-zh.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []map[string]string{measureWords, dropReasonWords} {
		for key, word := range words {
			if !strings.Contains(string(raw), key+`: "`+word+`"`) {
				t.Errorf("页面里没有 %s：%s", key, word)
			}
		}
	}
}

func TestRowText(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	row := func(code string, params map[string]any) model.PlatformRow {
		return rowOf(model.PlatformRowEtcd, model.ToneCrit, code, params)
	}
	for _, c := range []struct {
		row  model.PlatformRow
		want string
	}{
		{row(model.PlatformDiskSlow, map[string]any{"node": "node-1", "device": "sda", "measure": "flush", "ms": 7798.0}), "node-1 的 sda 刷写平均要 7.8 秒"},
		{row(model.PlatformDiskOK, map[string]any{"node": "node-1", "device": "sda", "measure": "write", "ms": 0.43}), "最慢的是 node-1 的 sda，写入平均 0.4 毫秒"},
		{row(model.PlatformEtcdFailed, map[string]any{"node": ""}), "控制面 上的 API server 说 etcd 没答"},
		{row(model.PlatformDNSNeverAnswered, map[string]any{"since": "2026-01-01T00:00:00Z"}), "从 01-01 09:00 Station 启动起，DNS 一次都没答过"},
	} {
		if got := RowText(c.row, jst); got != c.want {
			t.Errorf("得到「%s」，应为「%s」", got, c.want)
		}
	}
}

type fakeOpen struct {
	list []*aiops.Incident
	err  error
}

func (f fakeOpen) OpenIncidents(context.Context) ([]*aiops.Incident, error) { return f.list, f.err }

// 各行带上它对象没关闭的事件（同一个集群的）；读事件失败时各行照给
func TestService_IncidentID(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.podsDown["node-2"] = true
	l.step(3)
	open := fakeOpen{list: []*aiops.Incident{{ID: "inc-other", ClusterID: "d", Subject: node("node-2")}, {ID: "inc-1", ClusterID: "c", Subject: node("node-2")}}}
	got := NewService(l.tracker, open).PlatformHealth(t.Context(), "c")
	if got.Rows[0].IncidentID != "inc-1" || got.Rows[1].IncidentID != "" || got.Tone != model.ToneCrit {
		t.Errorf("%+v", got)
	}
	broken := NewService(l.tracker, fakeOpen{err: errors.New("db")}).PlatformHealth(t.Context(), "c")
	if len(broken.Rows) != 4 || broken.Rows[0].Tone != model.ToneCrit || broken.Rows[0].IncidentID != "" {
		t.Errorf("读事件失败时：%+v", broken)
	}
	if again := l.tracker.View("c"); again.Rows[0].IncidentID != "" {
		t.Error("改到了判断自己的那一份")
	}
}
