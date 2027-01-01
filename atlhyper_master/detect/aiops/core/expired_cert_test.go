package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/probe"
)

// 证书过期打不开了：「证书快到期」那一起归到打不开的那一起下面；因为别的打不开的、别的域名的不归
func TestLink_CertExpiringUnderExpired(t *testing.T) {
	for _, c := range []struct {
		name, reason, host, want string
	}{
		{"证书过期", probe.ErrorCertExpired, "shop.example.com", entryIncident},
		{"连不上", "", "shop.example.com", ""},
		{"过期的是另一个域名", probe.ErrorCertExpired, "other.example.com", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := openIncidentRepo(t)
			e := linkEngine(t, repo)
			for _, kind := range []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated} {
				cert := detectorChange(kind, "inc-cert", entrySubject, linkT0.Add(-72*time.Hour), linkT0.Add(-72*time.Hour))
				cert.Detector = &aiops.DetectorTrigger{Key: string(model.DetectorCertExpiring), Target: "shop.example.com", Value: 0}
				e.RecordExternalTransition(e.bgCtx, cert, nil)
			}
			for _, kind := range []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated} {
				down := detectorChange(kind, entryIncident, entrySubject, linkT0, linkT0)
				down.Detector = &aiops.DetectorTrigger{Key: string(model.DetectorProbeUnreachable), Target: c.host, Value: 3, Reason: c.reason}
				e.RecordExternalTransition(e.bgCtx, down, nil)
			}
			e.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))
			if got := e.LinkedRoot("inc-cert"); got != c.want {
				t.Errorf("归到 %q，该 %q", got, c.want)
			}
			if got := e.LinkedRoot(entryIncident); got != "" {
				t.Errorf("打不开的那一起不归到证书下面：%q", got)
			}
			after := linkEngine(t, repo) // 主控重启：打不开的原因从库里读回来
			after.reloadActiveIncidents(context.Background())
			after.reloadLinks()
			after.updateLinks(linkCluster, linkSubjects, linkT0.Add(2*time.Minute))
			if got := after.LinkedRoot("inc-cert"); got != c.want {
				t.Errorf("重启后归到 %q，该 %q", got, c.want)
			}
		})
	}
}
