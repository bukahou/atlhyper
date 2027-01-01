package detectorswitch

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

type fakeRepo struct {
	rows    map[string]bool
	listErr error
	setErr  error
}

func (f *fakeRepo) List(context.Context) (map[string]bool, error) { return f.rows, f.listErr }
func (f *fakeRepo) Set(_ context.Context, key string, enabled bool, _ time.Time) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.rows[key] = enabled
	return nil
}

func TestSwitchService(t *testing.T) {
	repo := &fakeRepo{rows: map[string]bool{"container": false, "baseline": true, "gone": false}}
	s := NewSwitchService(repo, map[model.DetectorKey]model.DetectorParams{model.DetectorAgentOffline: {OfflineSeconds: 60}})
	ctx := context.Background()

	if s.Enabled(model.DetectorContainer) != true {
		t.Fatal("没读库之前一律开着")
	}
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if s.Enabled(model.DetectorContainer) || !s.Enabled(model.DetectorBaseline) || !s.Enabled(model.DetectorAgentOffline) {
		t.Fatalf("读库后：容器关、基线开、没记录的开；%v", s.List())
	}

	l := s.List()
	if len(l.Detectors) != len(model.DetectorKeys) || l.Detectors[0].Key != model.DetectorBaseline || l.Detectors[6].Params.OfflineSeconds != 60 || l.Detectors[1].Key != model.DetectorSustained || l.Detectors[3].Key != model.DetectorMemoryFilling || l.Detectors[4].Key != model.DetectorRolloutStuck || l.Detectors[5].Key != model.DetectorJobFailed {
		t.Fatalf("列表按页面顺序、带参数：%+v", l)
	}

	d, err := s.Set(ctx, model.DetectorBaseline, false)
	if err != nil || d.Enabled || s.Enabled(model.DetectorBaseline) || repo.rows["baseline"] {
		t.Fatalf("关掉基线：%+v %v", d, err)
	}
	if _, err := s.Set(ctx, "node_offline", false); !errors.Is(err, ErrUnknownDetector) {
		t.Errorf("不认识的项：%v", err)
	}

	repo.setErr = errors.New("磁盘满")
	if _, err := s.Set(ctx, model.DetectorBaseline, true); err == nil || s.Enabled(model.DetectorBaseline) {
		t.Error("写库失败时开关保持原样")
	}
}

func TestSwitchService_LoadFails(t *testing.T) {
	s := NewSwitchService(&fakeRepo{listErr: errors.New("库坏了")}, nil)
	if err := s.Load(context.Background()); err == nil {
		t.Error("读不出开关要报错（启动失败），不能当成全开")
	}
}

// 「Job 失败」与别的自带检测同一套开关：默认开，能关，参数随列表给（判定失败后多久内算）
func TestSwitch_JobFailed(t *testing.T) {
	repo := &fakeRepo{rows: map[string]bool{}}
	s := NewSwitchService(repo, map[model.DetectorKey]model.DetectorParams{model.DetectorJobFailed: {JobFailedWindowSeconds: 900}})
	if err := s.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !s.Enabled(model.DetectorJobFailed) {
		t.Error("默认开")
	}
	d, err := s.Set(context.Background(), model.DetectorJobFailed, false)
	if err != nil || d.Enabled || d.Params.JobFailedWindowSeconds != 900 || d.Opens != model.DetectorOpensIncident {
		t.Errorf("能关、带参数、开事件：%+v %v", d, err)
	}
}
