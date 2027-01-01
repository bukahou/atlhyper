package slo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
)

type domainsQuery struct {
	service.Query
	resp *model.SLODomainsResponseV2
}

func (q domainsQuery) GetSLOPage(context.Context, string, string, string) (*model.SLODomainsResponseV2, error) {
	return q.resp, nil
}

// 入口列表：每个字段都填上（状态取合法值），响应与规格逐项一致
func TestDomainsV2_MatchesSpec(t *testing.T) {
	var resp model.SLODomainsResponseV2
	contract.Fill(&resp, model.ToneWarn)
	resp.Window, resp.Probes = "24h", model.SLOProbes{Unread: "timeout", Reason: model.ProbeReasonNoOTLPEndpoint}
	for i := range resp.Domains {
		d := &resp.Domains[i]
		d.Status, d.Missed, d.Outlook.Code, d.Outlook.Tone = "warning", []string{model.SLOMissedLatency}, model.SLOOutlookExhausts, model.ToneWarn
		d.Probe.State, d.Probe.Tag, d.Probe.Expect = model.ProbeStateDown, model.ProbeTagUnreachable, "2xx"
		d.Probe.Last.Scheme, d.Probe.Last.ErrorType = "https", "timeout"
		for j := range d.Probe.Bars {
			d.Probe.Bars[j].State = model.ProbeBarDown
		}
		for j := range d.Services {
			d.Services[j].Status = "healthy"
			if b := d.Services[j].Budget; b != nil {
				for k := range b.BurnRates {
					b.BurnRates[k].Status = "warn"
				}
			}
		}
		for j := range d.Bars7d {
			d.Bars7d[j].State = "crit"
		}
		if d.Budget != nil {
			for j := range d.Budget.BurnRates {
				d.Budget.BurnRates[j].Status = "crit"
			}
		}
		fixCoverage := func(c *model.SLOBackendCoverage) {
			c.Window, c.Basis = "1h", model.SLOBasisObservedBackends
			for k := range c.Missing {
				c.Missing[k].Reason = model.SLOBackendNoSamples
			}
		}
		for _, c := range []*model.SLOBackendCoverage{d.Coverage, d.TargetCoverage} {
			if c != nil {
				fixCoverage(c)
			}
		}
		for j := range d.BurnCoverage {
			fixCoverage(&d.BurnCoverage[j])
		}
	}
	rec := httptest.NewRecorder()
	NewSLOHandler(domainsQuery{resp: &resp}, nil).DomainsV2(rec, httptest.NewRequest(http.MethodGet, "/api/v2/slo/domains/v2?cluster_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/slo/domains/v2", http.StatusOK, rec.Body.Bytes())
}
