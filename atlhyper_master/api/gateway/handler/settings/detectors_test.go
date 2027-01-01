package settings

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeDetectors struct {
	key     model.DetectorKey
	enabled *bool
	err     error
}

func (f *fakeDetectors) Enabled(model.DetectorKey) bool { return true }
func (f *fakeDetectors) List() model.DetectorList {
	return model.DetectorList{Detectors: []model.Detector{
		{Key: model.DetectorBaseline, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{Sigma: 3, WindowSamples: 60, WarmupSamples: 100, SigmaFloorPercent: 5, ErrorRateSigmaFloorPoints: 0.5, SlowP99Ms: 5000, ErrorLogCount: 500, ErrorLogSeconds: 300, OverUsualTimes: 3}},
		{Key: model.DetectorContainer, Opens: model.DetectorOpensIncident, Enabled: false, Params: model.DetectorParams{Reasons: []string{"OOMKilled"}, RecentCrashSeconds: 600, RecentCrashStableSeconds: 300, RecentCrashRepeatSeconds: 1800}},
		{Key: model.DetectorSustained, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{WorseDays: 7, WorseErrorPercent: 1, WorseErrorTimes: 5, WorseManyErrorsPercent: 10,
			WorseLatencyTimes: 1.5, WorseSlowerMs: 50, WorseLogTimes: 5, WorseRequestsPercent: 20, WorseHoldSeconds: 600, WorseHoldManySeconds: 120, WorseNoRequestSeconds: 300, WorseOperationTimes: 2, WorseOperationRequests: 50, WorseOperationHoldSeconds: 1200}},
		{Key: model.DetectorMemoryFilling, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{MemoryAheadSeconds: 86400, MemoryRiseSeconds: 10800, MemoryNearPercent: 70, MemoryNewPercent: 85,
			MemoryKnownDays: 3, MemoryLongRisePercent: 65, MemoryUsualDays: 8}},
		{Key: model.DetectorRolloutStuck, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{RolloutDeadlineSeconds: 600}},
		{Key: model.DetectorJobFailed, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{JobFailedWindowSeconds: 900}},
		{Key: model.DetectorAgentOffline, Opens: model.DetectorOpensAlert, Enabled: true, Params: model.DetectorParams{OfflineSeconds: 60}},
		{Key: model.DetectorTelemetryGap, Opens: model.DetectorOpensAlert, Enabled: true, Params: model.DetectorParams{TelemetryGapSeconds: 600, TelemetrySteadySeconds: 300}},
		{Key: model.DetectorNodeAgentGone, Opens: model.DetectorOpensAlert, Enabled: true, Params: model.DetectorParams{NodeAgentGoneSeconds: 900}},
		{Key: model.DetectorMachineSilent, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{MachineSilentSeconds: 300}},
		{Key: model.DetectorScriptFailed, Opens: model.DetectorOpensIncident, Enabled: true},
		{Key: model.DetectorScriptLate, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{ScriptRuns: 3, ScriptGraceMinSeconds: 600, ScriptGraceMaxSeconds: 21600}},
		{Key: model.DetectorContainerStopped, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{ContainerGoneSeconds: 300, ContainerComposeRanSeconds: 600, ContainerRanSeconds: 86400}},
		{Key: model.DetectorDiskFilling, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{DiskFillWarnDays: 30, DiskFillCritDays: 7, DiskFillWarnLeftPercent: 5, DiskFillCritLeftPercent: 2, DiskFillSystemPercent: 90}},
		{Key: model.DetectorHardwareFailing, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{HardwareWearPercent: 90, HardwareWearOutDays: 90, HardwareMemoryPerDay: 10, HardwareGrowingDays: 7}},
		{Key: model.DetectorMiddlewareTrouble, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{MiddlewareTellSeconds: 300, MiddlewareBackSeconds: 600, MiddlewareFullPercent: 80,
			MiddlewareCritPercent: 95, MiddlewareLagMiB: 64, MiddlewareSilentSeconds: 30, MiddlewareEvictTimes: 5}},
		{Key: model.DetectorPlatformHealth, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{PlatformIntervalSeconds: 30, PlatformBadRounds: 3, PlatformSlowMs: 1000,
			DiskWriteHighMs: 100, DiskWriteHighSeconds: 120, DiskWriteCriticalMs: 1000, DiskWriteCriticalSeconds: 60}},
		{Key: model.DetectorProbeUnreachable, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{FailAfter: 3, ProbeIntervalSeconds: 30, RecoverSeconds: 600}},
		{Key: model.DetectorCertExpiring, Opens: model.DetectorOpensIncident, Enabled: true, Params: model.DetectorParams{CertWarnDays: 7, CertRenewLookbackDays: 3}},
	}}
}
func (f *fakeDetectors) Set(_ context.Context, key model.DetectorKey, enabled bool) (model.Detector, error) {
	f.key, f.enabled = key, &enabled
	if f.err != nil {
		return model.Detector{}, f.err
	}
	// 响应里每个参数字段都出现一次（契约核对）
	return model.Detector{Key: key, Enabled: enabled, Opens: model.DetectorOpens(key), Params: model.DetectorParams{
		Sigma: 3, WindowSamples: 60, WarmupSamples: 100, SigmaFloorPercent: 5, ErrorRateSigmaFloorPoints: 0.5, SlowP99Ms: 5000, ErrorLogCount: 500, ErrorLogSeconds: 300, OverUsualTimes: 3,
		Reasons: []string{"NotReady"}, RecentCrashSeconds: 600, RecentCrashStableSeconds: 300, RecentCrashRepeatSeconds: 1800, RolloutDeadlineSeconds: 600, JobFailedWindowSeconds: 900, OfflineSeconds: 60, TelemetryGapSeconds: 600, TelemetrySteadySeconds: 300, NodeAgentGoneSeconds: 900, MachineSilentSeconds: 300, ScriptRuns: 3, ScriptGraceMinSeconds: 600, ScriptGraceMaxSeconds: 21600, ContainerGoneSeconds: 300, ContainerComposeRanSeconds: 600, ContainerRanSeconds: 86400,
		MemoryAheadSeconds: 86400, MemoryRiseSeconds: 10800, MemoryNearPercent: 70, MemoryNewPercent: 85, MemoryKnownDays: 3, MemoryLongRisePercent: 65, MemoryUsualDays: 8,
		WorseDays: 7, WorseErrorPercent: 1, WorseErrorTimes: 5, WorseManyErrorsPercent: 10, WorseLatencyTimes: 1.5, WorseSlowerMs: 50, WorseLogTimes: 5, WorseRequestsPercent: 20, WorseOperationTimes: 2, WorseOperationRequests: 50, WorseOperationHoldSeconds: 1200,
		WorseHoldSeconds: 600, WorseHoldManySeconds: 120, WorseNoRequestSeconds: 300,
		FailAfter: 3, ProbeIntervalSeconds: 30, RecoverSeconds: 600, CertWarnDays: 7, CertRenewLookbackDays: 3,
		PlatformIntervalSeconds: 30, PlatformBadRounds: 3, PlatformSlowMs: 1000,
		DiskWriteHighMs: 100, DiskWriteHighSeconds: 120, DiskWriteCriticalMs: 1000, DiskWriteCriticalSeconds: 60,
		DiskFillWarnDays: 30, DiskFillCritDays: 7, DiskFillWarnLeftPercent: 5, DiskFillCritLeftPercent: 2, DiskFillSystemPercent: 90,
		MiddlewareTellSeconds: 300, MiddlewareBackSeconds: 600, MiddlewareFullPercent: 80, MiddlewareCritPercent: 95, MiddlewareLagMiB: 64, MiddlewareSilentSeconds: 30, MiddlewareEvictTimes: 5,
		HardwareWearPercent: 90, HardwareWearOutDays: 90, HardwareMemoryPerDay: 10, HardwareGrowingDays: 7,
	}}, nil
}

func TestDetectors_Responses(t *testing.T) {
	serve := func(svc detectorswitch.Switches, method, path, body string) *httptest.ResponseRecorder {
		h := NewDetectorsHandler(svc)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/notify/detectors", h.List)
		mux.HandleFunc("PUT /api/v2/notify/detectors/{key}", h.Update)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	f := &fakeDetectors{}
	rec := serve(f, http.MethodGet, "/api/v2/notify/detectors", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/notify/detectors", http.StatusOK, rec.Body.Bytes())

	rec = serve(f, http.MethodPut, "/api/v2/notify/detectors/agent_offline", `{"enabled":false}`)
	if rec.Code != http.StatusOK || f.key != model.DetectorAgentOffline || f.enabled == nil || *f.enabled {
		t.Fatalf("关掉：%d %s %+v", rec.Code, rec.Body, f)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/notify/detectors/{key}", http.StatusOK, rec.Body.Bytes())

	for name, body := range map[string]string{"缺 enabled（不当成关）": `{}`, "多了字段": `{"enabled":true,"x":1}`, "不是 JSON": `on`} {
		f := &fakeDetectors{}
		rec := serve(f, http.MethodPut, "/api/v2/notify/detectors/baseline", body)
		if rec.Code != http.StatusBadRequest || f.enabled != nil {
			t.Errorf("%s：期望 400 且没调服务，实际 %d %+v", name, rec.Code, f)
		}
		contract.AssertResponse(t, http.MethodPut, "/api/v2/notify/detectors/{key}", http.StatusBadRequest, rec.Body.Bytes())
	}

	rec = serve(&fakeDetectors{err: detectorswitch.ErrUnknownDetector}, http.MethodPut, "/api/v2/notify/detectors/node_offline", `{"enabled":false}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("不认识的项：%d", rec.Code)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/notify/detectors/{key}", http.StatusNotFound, rec.Body.Bytes())

	rec = serve(&fakeDetectors{err: errors.New("磁盘满")}, http.MethodPut, "/api/v2/notify/detectors/baseline", `{"enabled":false}`)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("保存失败：%d", rec.Code)
	}
	rec = serve(nil, http.MethodGet, "/api/v2/notify/detectors", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}
