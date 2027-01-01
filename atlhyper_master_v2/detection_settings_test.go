package atlhyper_master_v2

import (
	"context"
	"sync"

	"AtlHyper/atlhyper_master/notify/notifier/pipeline"
	"AtlHyper/atlhyper_master/store/database"
)

// remembered 读过一次就记着，直到 forget
type remembered[T any] struct {
	mu   sync.Mutex
	load func(ctx context.Context) (T, error)
	kept *T
}

func (r *remembered[T]) read(ctx context.Context) (T, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept == nil {
		value, err := r.load(ctx)
		if err != nil {
			return value, err
		}
		r.kept = &value
	}
	return *r.kept, nil
}

func (r *remembered[T]) forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kept = nil
}

// rememberedSettings 一个情形里不变的几张设置表：策略、路由规则、接收人、静默、维护时段（设了新的维护时段要 forget）；
// 加上在持续的告警（写一次就重新读）
type rememberedSettings struct {
	policy    rememberedPolicy
	rules     rememberedRules
	receivers rememberedReceivers
	silences  rememberedSilences
	windows   rememberedWindows
	alerts    rememberedAlerts
}

type (
	rememberedPolicy struct {
		database.NotifyPolicyRepository
		*remembered[*database.NotifyPolicy]
	}
	rememberedRules struct {
		database.NotifyRuleRepository
		*remembered[[]*database.NotifyRule]
	}
	rememberedReceivers struct {
		database.NotifyReceiverRepository
		*remembered[[]*database.NotifyReceiver]
	}
	rememberedSilences struct {
		database.NotifySilenceRepository
		*remembered[[]*database.NotifySilence]
	}
	rememberedWindows struct {
		database.MaintenanceWindowRepository
		*remembered[[]*database.MaintenanceWindow]
	}
	rememberedAlerts struct {
		database.NotifyAlertRepository
		*remembered[[]*database.NotifyAlert]
	}
)

func (r rememberedPolicy) Get(ctx context.Context) (*database.NotifyPolicy, error) {
	return r.read(ctx)
}

func (r rememberedRules) List(ctx context.Context) ([]*database.NotifyRule, error) {
	return r.read(ctx)
}

func (r rememberedReceivers) List(ctx context.Context) ([]*database.NotifyReceiver, error) {
	return r.read(ctx)
}

func (r rememberedSilences) List(ctx context.Context) ([]*database.NotifySilence, error) {
	return r.read(ctx)
}

func (r rememberedWindows) List(ctx context.Context) ([]*database.MaintenanceWindow, error) {
	return r.read(ctx)
}

func (r rememberedAlerts) ListFiring(ctx context.Context) ([]*database.NotifyAlert, error) {
	return r.read(ctx)
}

func (r rememberedAlerts) Upsert(ctx context.Context, alert *database.NotifyAlert) error {
	defer r.forget()
	return r.NotifyAlertRepository.Upsert(ctx, alert)
}

func rememberSettings(db *database.DB) *rememberedSettings {
	return &rememberedSettings{
		policy:    rememberedPolicy{db.NotifyPolicy, &remembered[*database.NotifyPolicy]{load: db.NotifyPolicy.Get}},
		rules:     rememberedRules{db.NotifyRule, &remembered[[]*database.NotifyRule]{load: db.NotifyRule.List}},
		receivers: rememberedReceivers{db.NotifyReceiver, &remembered[[]*database.NotifyReceiver]{load: db.NotifyReceiver.List}},
		silences:  rememberedSilences{db.NotifySilence, &remembered[[]*database.NotifySilence]{load: db.NotifySilence.List}},
		windows:   rememberedWindows{db.MaintenanceWindows, &remembered[[]*database.MaintenanceWindow]{load: db.MaintenanceWindows.List}},
		alerts:    rememberedAlerts{db.NotifyAlert, &remembered[[]*database.NotifyAlert]{load: db.NotifyAlert.ListFiring}},
	}
}

func (s *rememberedSettings) into(repos *pipeline.Repos) {
	repos.Policy, repos.Rules, repos.Receivers, repos.Silences, repos.Windows = s.policy, s.rules, s.receivers, s.silences, s.windows
	repos.Alerts = s.alerts
}

func (s *rememberedSettings) forget() { s.windows.forget() }
