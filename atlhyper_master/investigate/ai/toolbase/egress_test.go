package toolbase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/scrub"
)

// 假的连接串（一眼即假：example.com、占位口令）
const (
	fakeURL = "postgres://app:pa55-placeholder@db.example.com:5432/app"
	fakeDSN = "app:pa55-placeholder@tcp(db.example.com:3306)/app"
)

type leakParams struct {
	Mode string `json:"mode" jsonschema:"返回什么"`
	Note string `json:"note,omitempty" jsonschema:"随便写"`
}

// leakTools 一个内容档的假查询：clean 返回干净的日志；dirty 在正文与属性里各带一条假连接串；fail 失败且错误里带假连接串
func leakTools() *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[leakParams]{
		Name: "query_logs_fake", Description: "假日志", Permission: "logs.read", Sensitivity: toolkit.S1Content, Label: toolkit.LabelLogs,
		Refine: func(s *jsonschema.Schema) { s.Properties["mode"].Enum = []any{"clean", "dirty", "fail"} },
		Handler: func(ctx context.Context, _ string, p leakParams) (string, error) {
			switch p.Mode {
			case "fail":
				return "", fmt.Errorf("%w：连 %s 失败", toolkit.ErrNotFound, fakeDSN)
			case "dirty":
				return `{"logs":[{"body":"dial ` + fakeURL + ` refused","attributes":{"db.connection_string":"` + fakeDSN + `"}}]}`, nil
			}
			return `{"logs":[{"body":"dial postgres://db.example.com:5432/app refused","attributes":{"db.connection_string":"db.example.com:3306/app"}}]}`, nil
		},
	}))
	return reg
}

func newLeakBase(t *testing.T, audit *memAudit, reader *sdkmetric.ManualReader) Base {
	t.Helper()
	opts := Options{ContentRetention: 30 * 24 * time.Hour, Now: func() time.Time { return fixedNow }}
	if reader != nil {
		opts.Meter = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")
	}
	b, err := NewToolBase(leakTools(), audit, opts)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// redactionSum 内存指标读取器里 atlhyper.ai.egress.redactions 按 channel 合计
func redactionSum(t *testing.T, reader *sdkmetric.ManualReader, channel string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != EgressRedactionsMetric {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("指标类型 %T", m.Data)
			}
			for _, dp := range sum.DataPoints {
				if v, _ := dp.Attributes.Value(attribute.Key("channel")); v.AsString() == channel {
					n += dp.Value
				}
			}
		}
	}
	return n
}

// 对话与 MCP 两个通道：交出去的是占位、计数 2（正文、属性各一条），审计行带计数，内存指标 +2
func TestInvokeScrubsEgressOnChatAndMCP(t *testing.T) {
	mcp := Caller{Actor: Actor{Kind: ActorServiceAccount, UserID: 9, Name: "chatbot", Level: 1}, Channel: ChannelMCP, Allow: allowAll, Via: ViaToken(3)}
	for _, c := range []Caller{chatAlice, mcp} {
		audit, reader := &memAudit{}, sdkmetric.NewManualReader()
		b := newLeakBase(t, audit, reader)
		res, err := b.Invoke(context.Background(), c, Call{ClusterID: "c1", CallID: "x", Name: "query_logs_fake", Params: `{"mode":"dirty"}`})
		if err != nil {
			t.Fatalf("%s：%v", c.Channel, err)
		}
		if strings.Contains(res.ForModel, "pa55-placeholder") {
			t.Errorf("%s：原值交出去了：%s", c.Channel, res.ForModel)
		}
		for _, k := range []scrub.Kind{scrub.KindURLUserinfo, scrub.KindDSNPassword} {
			if !strings.Contains(res.ForModel, scrub.Placeholder(k)) {
				t.Errorf("%s：没有 %s 的占位：%s", c.Channel, k, res.ForModel)
			}
		}
		if scrub.Total(res.Redactions) != 2 {
			t.Errorf("%s：计数 %+v，应为 2", c.Channel, res.Redactions)
		}
		if st := res.Stored(fixedNow); scrub.Total(st.Redactions) != 2 || strings.Contains(st.Content, "pa55-placeholder") {
			t.Errorf("%s：存下的样子 %+v", c.Channel, st)
		}
		if len(audit.rows) != 1 {
			t.Fatalf("%s：审计 %d 行", c.Channel, len(audit.rows))
		}
		var body struct {
			Redactions []scrub.Count `json:"redactions"`
		}
		if err := json.Unmarshal([]byte(audit.rows[0].RequestBody), &body); err != nil || scrub.Total(body.Redactions) != 2 {
			t.Errorf("%s：审计里的计数 %+v（%v）：%s", c.Channel, body.Redactions, err, audit.rows[0].RequestBody)
		}
		if got := redactionSum(t, reader, string(c.Channel)); got != 2 {
			t.Errorf("%s：内存指标 %d，应为 2", c.Channel, got)
		}
	}
}

// 遮挡不改变流程：同一个工具返回带 / 不带假凭据的结果，除了给模型的文本与计数，其余逐项相同（错误、留存、档、审计的有无与状态）
func TestRedactionDoesNotChangeFlow(t *testing.T) {
	run := func(mode string) (*Result, error, *memAudit) {
		audit := &memAudit{}
		b := newLeakBase(t, audit, nil)
		res, err := b.Invoke(context.Background(), chatAlice, Call{ClusterID: "c1", CallID: "x", Name: "query_logs_fake", Params: `{"mode":"` + mode + `"}`})
		return res, err, audit
	}
	clean, errClean, auditClean := run("clean")
	dirty, errDirty, auditDirty := run("dirty")
	if errClean != nil || errDirty != nil {
		t.Fatalf("错误不同：%v / %v", errClean, errDirty)
	}
	if len(clean.Redactions) != 0 || scrub.Total(dirty.Redactions) == 0 {
		t.Fatalf("对照没起作用：clean %+v dirty %+v", clean.Redactions, dirty.Redactions)
	}
	if clean.Truncated != dirty.Truncated || clean.Access != dirty.Access || clean.Label != dirty.Label || clean.Keep != dirty.Keep ||
		len(clean.Refs) != len(dirty.Refs) || len(clean.Figure) != len(dirty.Figure) {
		t.Errorf("结果的其余字段不同：\n clean %+v\n dirty %+v", clean, dirty)
	}
	if len(auditClean.rows) != len(auditDirty.rows) {
		t.Fatalf("审计行数不同：%d / %d", len(auditClean.rows), len(auditDirty.rows))
	}
	a, d := auditClean.rows[0], auditDirty.rows[0]
	if a.StatusCode != d.StatusCode || a.Success != d.Success || a.ErrorMessage != d.ErrorMessage || a.Path != d.Path {
		t.Errorf("审计行不同：%+v / %+v", a, d)
	}
}

// 执行失败时交给模型的错误说明同样过兜底；错误的类型不变（errors.Is 照常）
func TestInvokeScrubsErrorText(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	b := newLeakBase(t, &memAudit{}, reader)
	_, err := b.Invoke(context.Background(), chatAlice, Call{ClusterID: "c1", CallID: "x", Name: "query_logs_fake", Params: `{"mode":"fail"}`})
	if err == nil {
		t.Fatal("应失败")
	}
	if strings.Contains(err.Error(), "pa55-placeholder") || !strings.Contains(err.Error(), scrub.Placeholder(scrub.KindDSNPassword)) {
		t.Errorf("错误说明没过兜底：%v", err)
	}
	if !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("错误的类型丢了：%v", err)
	}
	if got := redactionSum(t, reader, "chat"); got != 1 {
		t.Errorf("内存指标 %d，应为 1", got)
	}
}

// 审计里记的调用参数同样过兜底（参数是模型写的，可能抄进了它看到的凭据）
func TestAuditArgumentsScrubbed(t *testing.T) {
	audit := &memAudit{}
	b := newLeakBase(t, audit, nil)
	if _, err := b.Invoke(context.Background(), chatAlice, Call{ClusterID: "c1", CallID: "x", Name: "query_logs_fake",
		Params: `{"mode":"clean","note":"` + fakeURL + `"}`}); err != nil {
		t.Fatal(err)
	}
	body := audit.rows[0].RequestBody
	if strings.Contains(body, "pa55-placeholder") || !strings.Contains(body, scrub.Placeholder(scrub.KindURLUserinfo)) {
		t.Errorf("审计里的参数没过兜底：%s", body)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(body), &parsed); err != nil || parsed["arguments"] == nil {
		t.Errorf("换过之后参数仍应是 JSON：%v %s", err, body)
	}
}
