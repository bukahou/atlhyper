package toolbase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// 审计记下结果有多少个字符（截断之前的），失败的不记；查不到对象单列一类（404），不与工具坏了混在一起
func TestAuditRecordsResultSizeAndNotFound(t *testing.T) {
	type params struct {
		Name string `json:"name" jsonschema:"名字"`
	}
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[params]{Name: "look", Description: "看看", Permission: toolkit.PermClusterRead, Sensitivity: toolkit.S0Shape,
		Handler: func(_ context.Context, _ string, p params) (string, error) {
			if p.Name == "gone" {
				return "", fmt.Errorf("%w：Pod shop/gone", toolkit.ErrNotFound)
			}
			return "结果正好十个字符长啊", nil
		}}))
	audit := &memAudit{}
	b, err := NewToolBase(reg, audit, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := Caller{Channel: ChannelMCP, Allow: allowAll, Actor: Actor{Name: "svc"}, ResultLimit: 4}
	res, err := b.Invoke(context.Background(), c, Call{ClusterID: "c1", Name: "look", Params: `{"name":"x"}`})
	if err != nil || !res.Truncated {
		t.Fatal(err, res)
	}
	if _, err := b.Invoke(context.Background(), c, Call{ClusterID: "c1", Name: "look", Params: `{"name":"gone"}`}); !errors.Is(err, toolkit.ErrNotFound) {
		t.Fatal(err)
	}
	if !strings.Contains(audit.rows[0].RequestBody, `"resultChars":10`) {
		t.Errorf("结果大小：%s", audit.rows[0].RequestBody)
	}
	if r := audit.rows[1]; r.ErrorMessage != CodeNotFound || r.StatusCode != 404 || strings.Contains(r.RequestBody, "resultChars") {
		t.Errorf("查不到对象：%+v", r)
	}
}
