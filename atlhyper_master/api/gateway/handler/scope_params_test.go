package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// env 参数：不带 = 全部环境（nil）；带空值 = 未标环境；超长不认
func TestEnvParam(t *testing.T) {
	get := func(q string) (*string, bool) {
		return EnvParam(httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?cluster_id=c1"+q, nil))
	}
	if env, ok := get(""); env != nil || !ok {
		t.Errorf("不带：%v %v", env, ok)
	}
	if env, ok := get("&env="); env == nil || *env != "" || !ok {
		t.Errorf("带空值：%v %v", env, ok)
	}
	if env, ok := get("&env=prod"); env == nil || *env != "prod" || !ok {
		t.Errorf("带值：%v %v", env, ok)
	}
	if _, ok := get("&env=" + strings.Repeat("x", maxEnvParamLen+1)); ok {
		t.Error("超长应当不认")
	}
}
