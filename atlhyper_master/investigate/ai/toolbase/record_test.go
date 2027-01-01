package toolbase

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

type recordParams struct {
	Path string `json:"path" jsonschema:"路径"`
}

// 只记下读了什么的结果：模型拿全文、Record 是那一句；调用方建的 Run 照抄进每次调用
func TestInvoke_RecordAndRun(t *testing.T) {
	reg := toolkit.NewRegistry()
	var runs []*toolkit.Run
	reg.Register(toolkit.MustDefine(toolkit.Spec[recordParams]{
		Name: "read_code", Description: "读", Permission: "code.read", Sensitivity: toolkit.S1Content, Label: toolkit.LabelCode,
		Handler: func(ctx context.Context, _ string, p recordParams) (string, error) {
			inv, _ := toolkit.InvocationFrom(ctx)
			runs = append(runs, inv.Run)
			return toolkit.WithRecord("仓库 example-org/example-repo @ 3333333 · "+p.Path+" 第 1–2 行\nfunc pay() {}", "仓库 example-org/example-repo @ 3333333 · "+p.Path+" 第 1–2 行")
		},
	}))
	b, err := NewToolBase(reg, &memAudit{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	run := toolkit.NewRun()
	c := Caller{Actor: SystemActor(2), Channel: ChannelAnalysis, Allow: allowAll, Run: run}
	for i := 0; i < 2; i++ {
		res, err := b.Invoke(context.Background(), c, Call{Name: "read_code", Params: `{"path":"internal/checkout/api.go"}`})
		if err != nil {
			t.Fatal(err)
		}
		if res.Record != "仓库 example-org/example-repo @ 3333333 · internal/checkout/api.go 第 1–2 行" || res.ForModel == res.Record || res.ForModel == "" {
			t.Fatalf("全文 %q 记下 %q", res.ForModel, res.Record)
		}
	}
	if len(runs) != 2 || runs[0] != run || runs[1] != run {
		t.Fatalf("Run 没照抄：%v", runs)
	}
	// 阳性对照：普通结果没有 Record
	reg2 := toolkit.NewRegistry()
	reg2.Register(toolkit.MustDefine(toolkit.Spec[recordParams]{Name: "plain", Description: "读", Permission: "code.read", Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, recordParams) (string, error) { return "原样", nil }}))
	b2, _ := NewToolBase(reg2, &memAudit{}, Options{})
	res, err := b2.Invoke(context.Background(), c, Call{Name: "plain", Params: `{"path":"x"}`})
	if err != nil || res.Record != "" || res.ForModel != "原样" {
		t.Fatalf("%+v %v", res, err)
	}
}
