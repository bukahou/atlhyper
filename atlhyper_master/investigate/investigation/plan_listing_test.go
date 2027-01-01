package investigation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

type listedPlans struct {
	listing *model.PlanListing
	err     error
}

func (p listedPlans) ListPlans(context.Context, string, string, int) (*model.PlanListing, error) {
	return p.listing, p.err
}

// 方案一节：没读到、没有、只列了一部分、上一起留下的，各写各的
func TestPlanEvidence_SaysWhatWasRead(t *testing.T) {
	render := func(src PlanLister) string {
		e := &Enricher{sources: sources{planSource: src}}
		return e.sources.readPlans(context.Background(), &database.AIOpsIncident{ID: "inc-2", ClusterID: "c1"}).render(time.UTC)
	}
	unread := render(listedPlans{err: errors.New("库忙")})
	if !strings.Contains(unread, "没读到") || strings.Contains(unread, "没有：") {
		t.Errorf("读失败要写没读到：%q", unread)
	}
	none := render(listedPlans{listing: &model.PlanListing{}})
	if !strings.Contains(none, "没有：") || strings.Contains(none, "没读到") {
		t.Errorf("没有方案要写没有：%q", none)
	}
	three := int32(3)
	change := model.PlanChange{Kind: model.ChangeScale, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Replicas: &three}
	listing := &model.PlanListing{Plans: []*model.ActionPlan{{Title: "加副本", Status: model.PlanProposed, Change: change}}, FinishedOmitted: 7,
		Leftover: []*model.ActionPlan{{Title: "再加副本", IncidentID: "inc-1", Status: model.PlanFailed, Change: change}}}
	some := render(listedPlans{listing: listing})
	for _, want := range []string{"待批准", "另有 7 份更早结束的方案没列出来", "上一起事件（inc-1）留下的", "改动还留在对象上"} {
		if !strings.Contains(some, want) {
			t.Errorf("要写 %q：%s", want, some)
		}
	}
	listing.Leftover[0].ChangeGone = true
	if gone := render(listedPlans{listing: listing}); !strings.Contains(gone, "现在已不是它设的值") || strings.Contains(gone, "改动还留在") {
		t.Errorf("后来又被改过的：%s", gone)
	}
	if got := render(nil); got != "" {
		t.Errorf("没接上方案时不写这一节：%q", got)
	}
}
