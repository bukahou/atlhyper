package incidents

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

type fakePostmortemRepo struct{ statuses map[string]string }

func (f *fakePostmortemRepo) Get(context.Context, string) (*database.IncidentPostmortem, error) {
	return nil, nil
}
func (f *fakePostmortemRepo) Save(context.Context, *database.IncidentPostmortem) error { return nil }
func (f *fakePostmortemRepo) Statuses(context.Context, []string) (map[string]string, error) {
	return f.statuses, nil
}

func TestWithPostmortems(t *testing.T) {
	q := &AIOpsQuery{Postmortems: &fakePostmortemRepo{statuses: map[string]string{"a": "confirmed"}}}
	list := []*aiops.Incident{
		{ID: "a", State: aiops.StateStable, Severity: "critical"},
		{ID: "b", State: aiops.StateRecovery, Severity: "critical"},
		{ID: "c", State: aiops.StateStable, Severity: "medium"},
		{ID: "d", State: aiops.StateIncident, Severity: "critical"},
	}
	if err := q.withPostmortems(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	want := []string{"confirmed", "none", "skipped", ""}
	for i, inc := range list {
		if inc.PostmortemStatus != want[i] {
			t.Errorf("%s：期望 %q，实际 %q", inc.ID, want[i], inc.PostmortemStatus)
		}
	}
}
