package apm

import "testing"

func TestEncodeServiceName_NoEnvUnchanged(t *testing.T) {
	for _, name := range []string{"checkout", "a/b", "gateway-v2", "", "x%y"} {
		if got := EncodeServiceName(name, ""); got != name {
			t.Errorf("EncodeServiceName(%q, \"\") = %q，环境为空时应与名字逐字相同", name, got)
		}
		if got := ServiceNodeID("shop", name, ""); got != "shop/"+name {
			t.Errorf("ServiceNodeID 环境为空 = %q", got)
		}
	}
}

func TestEncodeServiceName_RoundTrip(t *testing.T) {
	cases := []struct{ name, env string }{
		{"checkout", "dev"},
		{"checkout", "prod"},
		{"a/b", "dev"},
		{"user@host", ""},
		{"user@host", "prod"},
		{"pct%name", "env%1"},
		{"gateway", "team/a@b"},
		{"空白 名字", "环境"},
	}
	for _, c := range cases {
		seg := EncodeServiceName(c.name, c.env)
		n, e := DecodeServiceName(seg)
		if n != c.name || e != c.env {
			t.Errorf("(%q,%q) → %q → (%q,%q)", c.name, c.env, seg, n, e)
		}
	}
	if seg := EncodeServiceName("checkout", "dev"); seg != "checkout@dev" {
		t.Errorf("普通名字与环境 = %q", seg)
	}
	if seg := EncodeServiceName("a/b", "team/x"); seg != "a%2Fb@team%2Fx" {
		t.Errorf("带斜杠 = %q", seg)
	}
}

func TestDecodeServiceName_NoSeparatorOrBadEscape(t *testing.T) {
	if n, e := DecodeServiceName("checkout"); n != "checkout" || e != "" {
		t.Errorf("没有分隔 = (%q,%q)", n, e)
	}
	if n, e := DecodeServiceName("bad%zz@dev"); n != "bad%zz@dev" || e != "" {
		t.Errorf("转义写错整段当名字 = (%q,%q)", n, e)
	}
}

func TestParseServiceNodeID_RoundTrip(t *testing.T) {
	cases := []struct{ ns, name, env string }{{"shop", "checkout", ""}, {"shop", "checkout", "prod"}, {"", "a@b", "dev"}}
	for _, c := range cases {
		ns, name, env, ok := ParseServiceNodeID(ServiceNodeID(c.ns, c.name, c.env))
		if !ok || ns != c.ns || name != c.name || env != c.env {
			t.Errorf("%+v → %q %q %q %v", c, ns, name, env, ok)
		}
	}
	if _, _, _, ok := ParseServiceNodeID("mysql:orders"); ok {
		t.Error("数据库的 Id 不是服务节点")
	}
}
