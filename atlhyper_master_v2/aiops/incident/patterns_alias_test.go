package incident

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// listByEntityRepo 只实现按实体查历史：记下查的是哪些键，按键给事件
type listByEntityRepo struct {
	database.AIOpsIncidentRepository
	asked []string
	byKey map[string][]*database.AIOpsIncident
}

func (r *listByEntityRepo) ListByEntity(_ context.Context, _ string, keys []string, _ time.Time) ([]*database.AIOpsIncident, error) {
	r.asked = keys
	var out []*database.AIOpsIncident
	for _, k := range keys {
		out = append(out, r.byKey[k]...)
	}
	return out, nil
}

// 带环境的服务实体查以前的几回：去掉环境的旧键一起查，换键之前的事件照样列在这个服务名下；不带环境的键只查它自己
func TestGetPatterns_LegacyServiceKeyAlias(t *testing.T) {
	started := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	repo := &listByEntityRepo{byKey: map[string][]*database.AIOpsIncident{
		"shop/service/checkout": {{ID: "inc-old", Subject: "shop/service/checkout", StartedAt: started, DurationS: 60}},
	}}
	s := &Store{repo: repo}
	patterns, err := s.GetPatterns(context.Background(), "c1", "shop/service/checkout@dev", started.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repo.asked, []string{"shop/service/checkout@dev", "shop/service/checkout"}) {
		t.Errorf("查的键：%v", repo.asked)
	}
	if len(patterns) != 1 || len(patterns[0].Incidents) != 1 || patterns[0].Incidents[0].ID != "inc-old" {
		t.Errorf("换键之前的事件应列出：%+v", patterns)
	}
	if _, err := s.GetPatterns(context.Background(), "c1", "shop/pod/api-1", started); err != nil || !slices.Equal(repo.asked, []string{"shop/pod/api-1"}) {
		t.Errorf("别的实体只查自己：%v %v", repo.asked, err)
	}
}
