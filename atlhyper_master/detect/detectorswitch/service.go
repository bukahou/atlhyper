package detectorswitch

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// SwitchService 开关存在库里，读走内存（每份快照、每轮心跳都要问一次）
type SwitchService struct {
	repo   database.NotifyDetectorRepository
	params map[model.DetectorKey]model.DetectorParams
	now    func() time.Time

	mu       sync.RWMutex
	disabled map[model.DetectorKey]bool // 只记关着的；没有记录 = 开着
}

// NewSwitchService params 由装配方从各检测自己的常量填（这里不另写一份）
func NewSwitchService(repo database.NotifyDetectorRepository, params map[model.DetectorKey]model.DetectorParams) *SwitchService {
	return &SwitchService{repo: repo, params: params, now: time.Now, disabled: map[model.DetectorKey]bool{}}
}

// Load 启动时从库里读出各项开关；读不出来就启动失败（不能把关掉的当成开着）
func (s *SwitchService) Load(ctx context.Context) error {
	rows, err := s.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("读自带检测的开关: %w", err)
	}
	disabled := map[model.DetectorKey]bool{}
	for key, enabled := range rows {
		if !enabled && known(model.DetectorKey(key)) {
			disabled[model.DetectorKey(key)] = true
		}
	}
	s.mu.Lock()
	s.disabled = disabled
	s.mu.Unlock()
	return nil
}

// Enabled 没登记的项一律当开着（检测方不会问到它们）
func (s *SwitchService) Enabled(key model.DetectorKey) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return !s.disabled[key]
}

// List 按页面顺序列出各项
func (s *SwitchService) List() model.DetectorList {
	out := model.DetectorList{Detectors: make([]model.Detector, 0, len(model.DetectorKeys))}
	for _, key := range model.DetectorKeys {
		out.Detectors = append(out.Detectors, s.detector(key))
	}
	return out
}

// Set 先写库再改内存：写失败时开关保持原样
func (s *SwitchService) Set(ctx context.Context, key model.DetectorKey, enabled bool) (model.Detector, error) {
	if !known(key) {
		return model.Detector{}, ErrUnknownDetector
	}
	if err := s.repo.Set(ctx, string(key), enabled, s.now()); err != nil {
		return model.Detector{}, fmt.Errorf("保存自带检测的开关: %w", err)
	}
	s.mu.Lock()
	if enabled {
		delete(s.disabled, key)
	} else {
		s.disabled[key] = true
	}
	s.mu.Unlock()
	return s.detector(key), nil
}

func (s *SwitchService) detector(key model.DetectorKey) model.Detector {
	return model.Detector{Key: key, Enabled: s.Enabled(key), Opens: model.DetectorOpens(key), Params: s.params[key]}
}

func known(key model.DetectorKey) bool {
	return slices.Contains(model.DetectorKeys, key)
}

var _ Switches = (*SwitchService)(nil)
