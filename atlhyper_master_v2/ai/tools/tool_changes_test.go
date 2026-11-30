package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

type fakeChangesReader struct{ got model.ChangeListQuery }

func (f *fakeChangesReader) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.got = q
	return &model.ChangeListResponse{Total: 1, Items: []model.ChangeItem{{
		At: "2026-11-30T05:00:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/checkout"},
		Detail: []byte(`{"images":[]}`), Actor: "someone", Source: "k8s",
	}}}, nil
}

func TestListChanges_DefaultsAndNoActor(t *testing.T) {
	r := &fakeChangesReader{}
	now := time.Date(2026, 11, 30, 5, 10, 0, 0, time.UTC)
	out, err := listChanges(context.Background(), r, "c1", changesParams{Kinds: []string{"rollout"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.got.ClusterID != "c1" || !r.got.From.Equal(now.Add(-180*time.Minute)) || !r.got.To.Equal(now) || r.got.Limit != 30 || r.got.WithActor {
		t.Errorf("查询 %+v", r.got)
	}
	if strings.Contains(out, "someone") || !strings.Contains(out, `"entity":"shop/deployment/checkout"`) || !strings.Contains(out, `"total":1`) {
		t.Errorf("输出 %s", out)
	}
}
