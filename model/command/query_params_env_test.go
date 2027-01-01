package command

import "testing"

// env 经指令参数来回：不给 = nil（全部环境），给空串 = 未标环境（不被 omitempty 吞掉），给值原样
func TestQueryTracesParams_EnvRoundTrip(t *testing.T) {
	none, dev := "", "dev"
	for _, c := range []struct {
		name string
		in   *string
	}{{"不给", nil}, {"未标环境", &none}, {"给值", &dev}} {
		var out QueryTracesParams
		if err := ParseParams(QueryTracesParams{SubAction: TraceHTTPStats, Service: "checkout", Namespace: "shop", Env: c.in}.ToParams(), &out); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if (out.Env == nil) != (c.in == nil) || (out.Env != nil && *out.Env != *c.in) {
			t.Errorf("%s：%v", c.name, out.Env)
		}
		if s := out.Scope(); s.Namespace != "shop" || (s.Env == nil) != (c.in == nil) {
			t.Errorf("%s：范围 %+v", c.name, s)
		}
	}
	long := string(make([]byte, 129))
	if err := (QueryTracesParams{SubAction: TraceHTTPStats, Service: "checkout", Env: &long}).Validate(); err == nil {
		t.Error("env 超长应当不认")
	}
}
