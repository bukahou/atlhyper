package logger

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

// recordAttrs 出口收到的一条记录的全部字段（WithAttrs 带进来的在前），组按「组.键」展开
func recordAttrs(r capturedRecord) map[string]string {
	out := map[string]string{}
	var walk func(prefix string, a slog.Attr)
	walk = func(prefix string, a slog.Attr) {
		v := a.Value.Resolve()
		if v.Kind() == slog.KindGroup {
			for _, g := range v.Group() {
				walk(prefix+a.Key+".", g)
			}
			return
		}
		out[prefix+a.Key] = v.String()
	}
	for _, a := range r.attrs {
		walk("", a)
	}
	r.record.Attrs(func(a slog.Attr) bool {
		walk("", a)
		return true
	})
	return out
}

// 只写本地的字段（登录名、用户的角色、做事的人、来源地址、Agent 的原始错误）不交给出口，stdout 照写；
// 对照：同一条里的用户编号、模块名与别的字段照交；With 带进来的、组里的同样去掉
func TestSetExport_LocalOnlyKeysStayLocal(t *testing.T) {
	resetExportForTest(t)
	var buf bytes.Buffer
	Init(Config{Level: "info", Format: "text", Output: &buf})
	exp := newCaptureHandler()
	SetExport(exp)

	mod := Module("Auth")
	mod.Info("登录成功", "user_id", 7, KeyUsername, "user-a", KeyUserRole, 3)
	mod.With(KeyActor, "user-b", "cluster", "cluster-a").Warn("声明了组件", "kind", "Gateway")
	mod.Warn("Agent 查询失败", "code", "failed", KeyAgentError, "agent raw error placeholder",
		slog.Group("caller", KeyClientAddress, "203.0.113.7", "channel", "mcp"))

	got := exp.all()
	if len(got) != 3 {
		t.Fatalf("出口应收到 3 条，实际 %d", len(got))
	}
	for _, r := range got {
		attrs := recordAttrs(r)
		for k := range attrs {
			last := k[strings.LastIndexByte(k, '.')+1:]
			if _, local := localOnlyKeys[last]; local {
				t.Errorf("%q：%s=%q 不该交给出口", r.record.Message, k, attrs[k])
			}
		}
	}
	// 阳性对照：别的字段照交
	if a := recordAttrs(got[0]); a["user_id"] != "7" || a["module"] != "Auth" {
		t.Errorf("登录成功那条应带用户编号与模块名：%v", a)
	}
	if a := recordAttrs(got[1]); a["cluster"] != "cluster-a" || a["kind"] != "Gateway" {
		t.Errorf("With 带进来的其余字段照交：%v", a)
	}
	if a := recordAttrs(got[2]); a["code"] != "failed" || a["caller.channel"] != "mcp" {
		t.Errorf("类别码与组里别的字段照交：%v", a)
	}
	// stdout 照写这些字段
	for _, want := range []string{"username=user-a", "userRole=3", "actor=user-b", "agentError=\"agent raw error placeholder\"", "caller.clientAddress=203.0.113.7"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("stdout 应照写 %s：%q", want, buf.String())
		}
	}
}

// 没有只写本地的字段时，出口收到的记录与原来一样（不重建）
func TestSetExport_NoLocalOnlyKeysUnchanged(t *testing.T) {
	resetExportForTest(t)
	Init(Config{Level: "info", Format: "text", Output: &bytes.Buffer{}})
	exp := newCaptureHandler()
	SetExport(exp)
	Module("X").InfoContext(context.Background(), "快照处理完成", "cluster", "cluster-a", "pods", 3)
	got := exp.all()
	if len(got) != 1 || got[0].record.NumAttrs() != 2 {
		t.Fatalf("应原样交出：%v", got)
	}
}
