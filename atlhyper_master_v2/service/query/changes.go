package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// userNameReader 按编号取用户（只用来显示操作人）
type userNameReader interface {
	GetByID(ctx context.Context, id int64) (*database.User, error)
}

// planStepReader 时间线要的方案数据：时间窗里的步骤、哪些指令是方案下发的
type planStepReader interface {
	StepsBetween(ctx context.Context, q database.ActionPlanStepQuery) ([]database.ActionPlanStepRow, int64, error)
	PlanCommandIDs(ctx context.Context, commandIDs []string) (map[string]bool, error)
}

// ChangeQuery 变更时间线（满足 service.QueryChanges）：快照比对的记录 + 指令历史里的写指令，合并后按时间倒序
type ChangeQuery struct {
	events   database.ChangeEventRepository
	commands database.CommandHistoryRepository
	users    userNameReader
	plans    planStepReader   // 可选：方案执行 / 已改回两种变更
	audit    auditReader      // 可选：AtlHyper 自己的设置改了（审计记录）
	watch    watchStartReader // 可选：从什么时候开始看这个集群（再往前没在看，不能说成没有变更）
}

// watchStartReader 从什么时候开始看一个集群，没记过为零值（database.ClusterWatchRepository 满足）
type watchStartReader interface {
	StartedAt(ctx context.Context, clusterID string) (time.Time, error)
}

// watchedWithin 从什么时候开始看这个集群，落在 from 之后才给（见 model.WatchedWithin）；没接上时为 nil
func watchedWithin(ctx context.Context, watch watchStartReader, clusterID string, from time.Time) (*string, error) {
	if watch == nil {
		return nil, nil
	}
	started, err := watch.StartedAt(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读从什么时候开始看这个集群: %w", err)
	}
	return model.WatchedWithin(started, from), nil
}

// auditReader 审计记录（database.AuditRepository 满足）
type auditReader interface {
	List(ctx context.Context, opts database.AuditQueryOpts) ([]*database.AuditLog, error)
	Count(ctx context.Context, opts database.AuditQueryOpts) (int64, error)
}

// NewChangeQuery 创建 ChangeQuery
func NewChangeQuery(events database.ChangeEventRepository, commands database.CommandHistoryRepository, users userNameReader) *ChangeQuery {
	return &ChangeQuery{events: events, commands: commands, users: users}
}

// ListChanges 几个来源（快照比对的记录、方案的步骤、AtlHyper 下发的写指令、设置的修改）各取最多 offset+limit 条，
// 合并后按时间倒序取 [offset, offset+limit)；total 是各来源满足条件的总数（已认作某条变更来源的指令、方案下发的指令不算）
func (q *ChangeQuery) ListChanges(ctx context.Context, in model.ChangeListQuery) (*model.ChangeListResponse, error) {
	out := &model.ChangeListResponse{Items: []model.ChangeItem{}, Filters: model.ChangeFilters{Kinds: changes.Kinds, Origins: changes.Origins}}
	since, err := watchedWithin(ctx, q.watch, in.ClusterID, in.From)
	if err != nil {
		return nil, err
	}
	out.RecordedSince = since
	fetch := in.Offset + in.Limit
	atlhyper := wantsOrigin(in.Origins, changes.OriginAtlHyper)
	names := map[int64]string{}
	// 按设置关联的对象（入口的域名、告警条件……）筛时只有设置的修改
	k8sSide := !isSettingEntity(in.EntityKey)

	if kinds := k8sKinds(in.Kinds); k8sSide && (in.Kinds == nil || len(kinds) > 0) {
		eq := database.ChangeEventQuery{ClusterID: in.ClusterID, Since: in.From, Until: in.To, EntityKey: in.EntityKey, Kinds: kinds,
			Namespace: in.Namespace, Origins: eventOrigins(in.Origins), Limit: fetch}
		rows, err := q.events.List(ctx, eq)
		if err != nil {
			return nil, fmt.Errorf("读变更记录: %w", err)
		}
		n, err := q.events.Count(ctx, eq)
		if err != nil {
			return nil, fmt.Errorf("数变更记录: %w", err)
		}
		out.Total += n
		for _, e := range rows {
			item := eventItem(e, in.WithActor)
			if e.CommandID != "" && in.WithActor {
				item.Actor = q.commandIssuer(ctx, e.CommandID, names)
			}
			out.Items = append(out.Items, item)
		}
	}

	// 方案的步骤：进入观察 = 方案执行，已改回 = 方案已改回
	if statuses := planStatuses(in.Kinds); k8sSide && q.plans != nil && atlhyper && len(statuses) > 0 {
		items, total, err := q.planItems(ctx, in, statuses, fetch)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, items...)
		out.Total += total
	}

	if k8sSide && wantsCommands(in.Kinds) && atlhyper {
		items, total, err := q.commandItems(ctx, in, fetch, names)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, items...)
		out.Total += total
	}

	if q.audit != nil && atlhyper && wantsKind(in.Kinds, changes.KindSettingChanged) && in.Namespace == "" {
		items, total, err := q.settingItems(ctx, in, fetch)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, items...)
		out.Total += total
	}

	sort.SliceStable(out.Items, func(i, j int) bool { return out.Items[i].At > out.Items[j].At })
	merged := len(out.Items)
	if in.Offset >= merged {
		out.Items = []model.ChangeItem{}
	} else {
		out.Items = out.Items[in.Offset:min(merged, fetch)]
	}
	if next := in.Offset + len(out.Items); len(out.Items) == in.Limit && (merged > next || out.Total > int64(next)) {
		out.NextOffset = &next
	}
	return out, nil
}

// changeRowsSlack 取几行时先多取几条：同一次发布的几个组件合成一行后仍够数
const changeRowsSlack = 40

// ListChangeRows 变更列表的行（同一次发布的几个组件合成一行）；offset 与 limit 都按行数。
// 每次都从时间窗里最新的一条合起，同一个时间窗往前翻页时一次发布不会被切成两行
func (q *ChangeQuery) ListChangeRows(ctx context.Context, in model.ChangeListQuery) (*model.ChangeRowsResponse, error) {
	want := in.Offset + in.Limit
	flat := in
	flat.Offset = 0
	for flat.Limit = want + changeRowsSlack; ; flat.Limit *= 2 {
		res, err := q.ListChanges(ctx, flat)
		if err != nil {
			return nil, err
		}
		rows := changes.ReleaseRows(res.Items)
		if res.NextOffset != nil && !rowsSettled(rows, want, res.Items) {
			continue
		}
		out := &model.ChangeRowsResponse{Rows: rows[min(in.Offset, len(rows)):min(want, len(rows))], Total: res.Total, Filters: res.Filters, RecordedSince: res.RecordedSince}
		if len(rows) > want {
			out.NextOffset = &want
		}
		return out, nil
	}
}

// rowsSettled 前 want 行不会再变：后面还有别的行，且取到的已经早过最后那一行还可能并进来的时间
func rowsSettled(rows []model.ChangeRow, want int, items []model.ChangeItem) bool {
	if len(rows) <= want {
		return false
	}
	last, err1 := time.Parse(time.RFC3339, rows[want-1].At)
	oldest, err2 := time.Parse(time.RFC3339, items[len(items)-1].At)
	return err1 != nil || err2 != nil || last.Sub(oldest) > changes.ReleaseWithin
}

// commandItems 写指令；方案下发的（方案那一路已经记了执行与改回）与已认作某条变更来源的（那条变更就是它）不再另列
func (q *ChangeQuery) commandItems(ctx context.Context, in model.ChangeListQuery, fetch int, names map[int64]string) ([]model.ChangeItem, int64, error) {
	opts := database.CommandQueryOpts{ClusterID: in.ClusterID, Actions: command.WriteActions(), Since: in.From, Until: in.To, Limit: fetch,
		TargetNamespace: in.Namespace}
	if in.EntityKey != "" {
		opts.TargetNamespace, opts.TargetKind, opts.TargetName = aiops.SplitEntityKey(in.EntityKey)
	}
	rows, err := q.commands.List(ctx, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("读指令历史: %w", err)
	}
	total, err := q.commands.Count(ctx, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("数指令历史: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, c := range rows {
		ids = append(ids, c.CommandID)
	}
	planCmds := map[string]bool{}
	if q.plans != nil {
		if planCmds, err = q.plans.PlanCommandIDs(ctx, ids); err != nil {
			return nil, 0, fmt.Errorf("查方案下发的指令: %w", err)
		}
	}
	absorbed, err := q.events.AbsorbedCommandIDs(ctx, in.ClusterID, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("查已认作变更来源的指令: %w", err)
	}
	items := make([]model.ChangeItem, 0, len(rows))
	for _, c := range rows {
		if planCmds[c.CommandID] || absorbed[c.CommandID] {
			total--
			continue
		}
		items = append(items, q.commandItem(ctx, c, in.WithActor, names))
	}
	return items, total, nil
}

// commandIssuer 指令的下发人（用户名）；查不到为空
func (q *ChangeQuery) commandIssuer(ctx context.Context, commandID string, names map[int64]string) string {
	c, err := q.commands.GetByCommandID(ctx, commandID)
	if err != nil || c == nil {
		return ""
	}
	return q.userName(ctx, c.UserID, names)
}

// eventOrigins 来源筛选交给变更表（早于记来源的记录已由迁移 50 补上来源，表里没有空串）
func eventOrigins(origins []string) []string {
	if len(origins) == 0 {
		return nil
	}
	return append([]string(nil), origins...)
}

// wantsOrigin 来源筛选包不包括这一种（不筛 = 包括）
func wantsOrigin(origins []string, origin string) bool {
	return len(origins) == 0 || slices.Contains(origins, origin)
}

// wantsKind 种类筛选包不包括这一种（不筛 = 包括）
func wantsKind(kinds []string, kind string) bool {
	return kinds == nil || slices.Contains(kinds, kind)
}

// LatestChangeAt 每个对象最近一次某种变更的时间（实体键 → 时间）
func (q *ChangeQuery) LatestChangeAt(ctx context.Context, clusterID, kind string) (map[string]time.Time, error) {
	return q.events.LatestByKind(ctx, clusterID, kind)
}

// k8sKinds 种类筛选里属于快照比对的那部分；nil = 不限
func k8sKinds(kinds []string) []string {
	if kinds == nil {
		return nil
	}
	out := []string{}
	for _, k := range kinds {
		if k != changes.KindCommand && k != changes.KindPlanExecuted && k != changes.KindPlanRolledBack && k != changes.KindSettingChanged {
			out = append(out, k)
		}
	}
	return out
}

// planItems 窗口内方案的执行与改回（一条查询，不受方案列表条数限制）；total 是满足条件的步骤数
func (q *ChangeQuery) planItems(ctx context.Context, in model.ChangeListQuery, statuses []string, fetch int) ([]model.ChangeItem, int64, error) {
	rows, total, err := q.plans.StepsBetween(ctx, database.ActionPlanStepQuery{
		ClusterID: in.ClusterID, TargetKey: in.EntityKey, Statuses: statuses, Since: in.From, Until: in.To, Limit: fetch,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("读方案的步骤: %w", err)
	}
	items := make([]model.ChangeItem, 0, len(rows))
	seen := map[string]bool{}
	for _, st := range rows {
		var change struct {
			Kind string `json:"kind"`
		}
		_ = json.Unmarshal([]byte(st.ChangeJSON), &change)
		detail, _ := json.Marshal(map[string]string{"planId": st.PlanID, "change": change.Kind})
		if ns, _, _ := aiops.SplitEntityKey(st.TargetKey); in.Namespace != "" && ns != in.Namespace {
			total--
			continue
		}
		item := model.ChangeItem{At: database.Stamp(st.At), Entity: changeEntity(st.TargetKey), Detail: detail, Source: changes.SourceAtlHyper, Origin: changes.OriginAtlHyper}
		switch st.Status {
		case model.PlanWatching:
			if model.PlanWatchMarker(st.Code) {
				continue // 标记步（滚动完成、等控制器）状态也是观察中：方案执行按执行完成那一步记
			}
			item.ID, item.Kind = "plan:"+st.PlanID+":executed", changes.KindPlanExecuted
			if in.WithActor {
				item.Actor = st.ApprovedBy
			}
		case model.PlanRolledBack:
			if st.Code != "" {
				total--
				continue // 改回之后接着看的那几步状态也是已改回：改回只按改回去完成那一步记
			}
			item.ID, item.Kind = "plan:"+st.PlanID+":rolled_back", changes.KindPlanRolledBack
		default:
			continue
		}
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		items = append(items, item)
	}
	return items, total, nil
}

// planStatuses 种类筛选对应的方案步骤状态；nil = 不限（两种都要）
func planStatuses(kinds []string) []string {
	if kinds == nil {
		return []string{model.PlanWatching, model.PlanRolledBack}
	}
	out := []string{}
	for _, k := range kinds {
		switch k {
		case changes.KindPlanExecuted:
			out = append(out, model.PlanWatching)
		case changes.KindPlanRolledBack:
			out = append(out, model.PlanRolledBack)
		}
	}
	return out
}

func wantsCommands(kinds []string) bool {
	if kinds == nil {
		return true
	}
	for _, k := range kinds {
		if k == changes.KindCommand {
			return true
		}
	}
	return false
}

func eventItem(e database.ChangeEvent, withActor bool) model.ChangeItem {
	item := model.ChangeItem{
		ID: e.ID, At: database.Stamp(e.At), Kind: e.Kind, Entity: changeEntity(e.EntityKey),
		Detail: json.RawMessage(e.Detail), Source: e.Source, Origin: e.Origin,
	}
	if !json.Valid(item.Detail) {
		item.Detail = json.RawMessage("{}")
	}
	if item.Kind == changes.KindRollout {
		item.Version = changes.VersionOf(item.Detail)
	}
	if withActor {
		item.Actor = e.Actor
	}
	return item
}

// commandItem 一条写指令。detail 只给动作、结果与指令编号（参数里可能有镜像等，展开审计可看全）
func (q *ChangeQuery) commandItem(ctx context.Context, c *database.CommandHistory, withActor bool, names map[int64]string) model.ChangeItem {
	key := aiops.EntityKey(c.TargetNamespace, strings.ToLower(c.TargetKind), c.TargetName)
	detail, _ := json.Marshal(map[string]string{"action": c.Action, "status": c.Status, "commandId": c.CommandID})
	item := model.ChangeItem{
		ID: "cmd:" + c.CommandID, At: database.Stamp(c.CreatedAt), Kind: changes.KindCommand, Entity: changeEntity(key),
		Detail: detail, Source: changes.SourceAtlHyper, Origin: changes.OriginAtlHyper,
	}
	if withActor {
		item.Actor = q.userName(ctx, c.UserID, names)
	}
	return item
}

// userName 用户编号 → 用户名（同一次查询里同一个人只查一次）；没有为空
func (q *ChangeQuery) userName(ctx context.Context, id int64, names map[int64]string) string {
	if id <= 0 || q.users == nil {
		return ""
	}
	name, ok := names[id]
	if !ok {
		if u, err := q.users.GetByID(ctx, id); err == nil && u != nil {
			name = u.Username
		}
		names[id] = name
	}
	return name
}

func changeEntity(key string) model.ChangeEntity {
	ns, kind, name := aiops.SplitEntityKey(key)
	return model.ChangeEntity{Key: key, Kind: kind, Namespace: ns, Name: name}
}
