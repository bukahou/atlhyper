// Package incidentflow 事件的处理流程：认领、转交、放手。
//
// 只有进行中的事件（warning / incident）能认领、转交与放手。每一步记进事件时间线（结构化的谁 / 转给谁 / 留言）。
// 每一步都带提交的人看到的处理人版本：事件仍在进行、版本没变才改（同一个事务里核对），改了版本前进一次（放手也算）；
// 期间别人改过处理人时按 ErrOwnerChanged 拒绝，不写时间线、不发活动。
// 转交只是指派：对方点「我来处理」才算接手（接手那一刻记进时间线，复盘的「接手」按它算）。
// 事件关闭后处理人保留（列表里显示「谁处理的」）。
//
// 时间线与处理人里的「谁」会给到模型与通知：没有名字的人记编号（database.User.FriendlyLabel），网页的接口交出去时才换成邮箱。
package incidentflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var (
	// ErrNotActive 事件已经不在进行中（只有进行中的能认领、转交）
	ErrNotActive = errors.New("事件已经不在进行中")
	// ErrTargetNotAllowed 转交的对象不存在、已停用、还没注册，或没有处理事件的权限
	ErrTargetNotAllowed = errors.New("只能转交给有处理事件权限的人")
	// ErrNoOwner 没人认领，谈不上放手
	ErrNoOwner = errors.New("这起事件没人认领")
	// ErrOwnerChanged 提交的人看到的处理人已经过时（期间有人认领、转交、接手或放手）：要刷新后再操作
	ErrOwnerChanged = errors.New("处理人已经变了")
)

// Owners 处理流程的对外入口（网关只认它）。seen 是提交的人看到的处理人版本（事件的 ownerVersion）
type Owners interface {
	Claim(ctx context.Context, incidentID string, userID, seen int64) (*aiops.IncidentOwner, error)
	Handoff(ctx context.Context, incidentID string, actorID, toUserID int64, note string, seen int64) (*aiops.IncidentOwner, error)
	Release(ctx context.Context, incidentID string, actorID, seen int64) error
	// Assignable 能接手事件的人（id 与显示名），不含 except（转交的人自己；0 = 不去掉谁）
	Assignable(ctx context.Context, except int64) ([]Assignee, error)
}

// Assignee 能接手事件的一个人
type Assignee struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Service Owners 的实现
type Service struct {
	owners    database.IncidentOwnerRepository
	incidents database.AIOpsIncidentRepository
	users     database.UserRepository
	// canManage 这一级角色有没有处理事件的权限（由网关的权限表给，本包不依赖网关）
	canManage func(role int) bool
	now       func() time.Time
	// listeners 每一步成功后通知谁（通知模块）；只在装配时登记
	listeners []aiops.ActivityListener
}

// NewIncidentFlow 创建处理流程服务
func NewIncidentFlow(owners database.IncidentOwnerRepository, incidents database.AIOpsIncidentRepository, users database.UserRepository, canManage func(role int) bool) *Service {
	return &Service{owners: owners, incidents: incidents, users: users, canManage: canManage, now: time.Now}
}

// SubscribeActivity 登记一个监听者：认领、转交、放手成功后各回调一次。只在装配时调用（启动前）
func (s *Service) SubscribeActivity(fn aiops.ActivityListener) {
	s.listeners = append(s.listeners, fn)
}

// Claim 我来处理（已经有人认领时由我接过来，同样记一条「认领」；转交给我、还在等接手的，这一条是接手）
func (s *Service) Claim(ctx context.Context, incidentID string, userID, seen int64) (*aiops.IncidentOwner, error) {
	if err := s.active(ctx, incidentID); err != nil {
		return nil, err
	}
	u, err := s.actor(ctx, userID)
	if err != nil {
		return nil, err
	}
	cur, err := s.owners.Get(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	d := aiops.OwnerChangeDetail{Actor: u.FriendlyLabel(), Accepted: cur != nil && cur.Awaiting && cur.UserID == u.ID}
	owner, err := s.setOwner(ctx, incidentID, seen, u, aiops.TimelineClaimed, d, false)
	if err == nil {
		s.publish(aiops.ActivityClaimed, incidentID, u, nil, "")
	}
	return owner, err
}

// actor 做这一步的人；库里没有这个用户也是错误（记到时间线上要写名字）
func (s *Service) actor(ctx context.Context, userID int64) (*database.User, error) {
	u, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("读用户 %d: %w", userID, err)
	}
	if u == nil {
		return nil, fmt.Errorf("用户 %d 不存在", userID)
	}
	return u, nil
}

// Handoff 转交给别人（对方要有处理事件的权限）：只是指派，对方点「我来处理」才算接手
func (s *Service) Handoff(ctx context.Context, incidentID string, actorID, toUserID int64, note string, seen int64) (*aiops.IncidentOwner, error) {
	if err := s.active(ctx, incidentID); err != nil {
		return nil, err
	}
	to, err := s.users.GetByID(ctx, toUserID)
	if err != nil {
		return nil, fmt.Errorf("读用户 %d: %w", toUserID, err)
	}
	if to == nil || !to.CanSignIn() || !s.canManage(to.Role) {
		return nil, ErrTargetNotAllowed
	}
	actor, err := s.actor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	d := aiops.OwnerChangeDetail{Actor: actor.FriendlyLabel(), To: to.FriendlyLabel(), Note: note}
	owner, err := s.setOwner(ctx, incidentID, seen, to, aiops.TimelineHandedOff, d, true)
	if err == nil {
		s.publish(aiops.ActivityHandedOff, incidentID, actor, to, note)
	}
	return owner, err
}

// Release 放手：没人处理了
func (s *Service) Release(ctx context.Context, incidentID string, actorID, seen int64) error {
	// 关闭后保留处理人（列表里显示「谁处理的」），不能放手
	if err := s.active(ctx, incidentID); err != nil {
		return err
	}
	// 没人认领在事务里判（先核对版本）：页面停在「有人」而别人已放手时是处理人已变，不是没人认领
	actor, err := s.actor(ctx, actorID)
	if err != nil {
		return err
	}
	d := aiops.OwnerChangeDetail{Actor: actor.FriendlyLabel()}
	entry, err := s.timelineEntry(incidentID, aiops.TimelineReleased, d)
	if err != nil {
		return err
	}
	// 核对、清处理人与记时间线同一个事务：任一步不成处理人不变，返回的失败与库里的状态一致
	if err := s.owners.Change(ctx, database.OwnerChange{IncidentID: incidentID, Expected: seen, Timeline: entry}); err != nil {
		return changeError(err)
	}
	s.publish(aiops.ActivityReleased, incidentID, actor, nil, "")
	return nil
}

// Assignable 见 Owners
func (s *Service) Assignable(ctx context.Context, except int64) ([]Assignee, error) {
	users, err := s.users.ListPeople(ctx)
	if err != nil {
		return nil, err
	}
	users = slices.DeleteFunc(users, func(u *database.User) bool { return !u.CanSignIn() || !s.canManage(u.Role) || u.ID == except })
	called := map[string]int{}
	for _, u := range users {
		called[u.FriendlyLabelInside()]++
	}
	out := []Assignee{}
	for _, u := range users {
		name := u.FriendlyLabelInside()
		if called[name] > 1 && u.Email != "" { // 用外部账号登录的，名字是那边给的，几个人可以一样：后面写上邮箱才选得对
			name += " · " + u.Email
		}
		out = append(out, Assignee{ID: u.ID, Name: name})
	}
	return out, nil
}

func (s *Service) active(ctx context.Context, incidentID string) error {
	inc, err := s.incidents.GetByID(ctx, incidentID)
	if err != nil {
		return err
	}
	if inc == nil {
		return model.ErrIncidentNotFound
	}
	if inc.State != string(aiops.StateWarning) && inc.State != string(aiops.StateIncident) {
		return ErrNotActive
	}
	return nil
}

// setOwner 改处理人；seen = 提交的人看到的处理人版本，awaiting = 转交（已指派，等对方接手）
func (s *Service) setOwner(ctx context.Context, incidentID string, seen int64, u *database.User, kind string, d aiops.OwnerChangeDetail, awaiting bool) (*aiops.IncidentOwner, error) {
	now := s.now().UTC()
	entry, err := s.timelineEntry(incidentID, kind, d)
	if err != nil {
		return nil, err
	}
	// 核对、改处理人与记时间线同一个事务：任一步不成处理人不变，返回的失败与库里的状态一致
	owner := &database.IncidentOwner{IncidentID: incidentID, UserID: u.ID, Name: u.FriendlyLabel(), ClaimedAt: now, Awaiting: awaiting}
	if err := s.owners.Change(ctx, database.OwnerChange{IncidentID: incidentID, Expected: seen, Owner: owner, Timeline: entry}); err != nil {
		return nil, changeError(err)
	}
	return &aiops.IncidentOwner{UserID: u.ID, Name: u.FriendlyLabel(), ClaimedAt: now, Awaiting: awaiting}, nil
}

// changeError 有条件的变更没成时，换成本包对外的错误（网关按它们回状态码与错误码）
func changeError(err error) error {
	switch {
	case errors.Is(err, database.ErrOwnerIncidentMissing):
		return model.ErrIncidentNotFound
	case errors.Is(err, database.ErrOwnerIncidentInactive):
		return ErrNotActive
	case errors.Is(err, database.ErrOwnerVersionChanged):
		return ErrOwnerChanged
	case errors.Is(err, database.ErrOwnerAbsent):
		return ErrNoOwner
	}
	return err
}

// timelineEntry 这一步在事件时间线上的那一条（结构化的谁 / 转给谁 / 留言）
func (s *Service) timelineEntry(incidentID, kind string, d aiops.OwnerChangeDetail) (*database.AIOpsIncidentTimeline, error) {
	b, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return &database.AIOpsIncidentTimeline{IncidentID: incidentID, Timestamp: s.now().UTC(), EventType: kind, Detail: string(b)}, nil
}

// publish 把这一步交给各监听者（通知模块）
func (s *Service) publish(kind aiops.ActivityKind, incidentID string, actor, to *database.User, note string) {
	activity := aiops.IncidentActivity{Kind: kind, IncidentID: incidentID, At: s.now().UTC(), Actor: actor.FriendlyLabel(), Note: note}
	if to != nil {
		activity.To = to.FriendlyLabel()
	}
	for _, fn := range s.listeners {
		fn(activity)
	}
}
