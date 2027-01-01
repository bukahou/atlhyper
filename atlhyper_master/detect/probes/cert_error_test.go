package probes

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/probe"
)

// 证书的三种问题各写清是哪一种，但照旧算没打开：没人配置过、从来没打开成功过的也报
func TestStanding_CertErrorsAreFailures(t *testing.T) {
	for _, kind := range []string{probe.ErrorTLS, probe.ErrorCertUntrusted, probe.ErrorCertExpired, probe.ErrorCertName} {
		r := rule{target: probe.DefaultTarget("shop.example.com")}
		bad := probe.Attempt{At: "2026-01-10T12:00:00Z", Path: "/", ErrorType: kind}
		state, failures, _ := standing(r, &probe.HostLatest{Host: "shop.example.com", Attempts: []probe.Attempt{bad, bad, bad}})
		if state != model.ProbeStateDown || failures != probe.DefaultFail {
			t.Errorf("%s：%s，连续 %d 次", kind, state, failures)
		}
	}
}
