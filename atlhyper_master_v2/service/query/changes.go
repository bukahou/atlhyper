package query

import (
	"context"
	"encoding/json"
	"fmt"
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

// ChangeQuery 变更时间线（满足 service.QueryChanges）：快照比对的记录 + 指令历史里的写指令，合并后按时间倒序
type ChangeQuery struct {
	events   database.ChangeEventRepository
	commands database.CommandHistoryRepository
	users    userNameReader
	plans    database.ActionPlanRepository // 可选：方案执行 / 已改回两种变更
}

// NewChangeQuery 创建 ChangeQuery
func NewChangeQuery(events database.ChangeEventRepository, commands database.CommandHistoryRepository, users userNameReader) *ChangeQuery {
	return &ChangeQuery{events: events, commands: commands, users: users}
}

// ListChanges 两个来源各取最多 limit 条，合并后截到 limit；total 是两个来源满足条件的总数
func (q *ChangeQuery) ListChanges(ctx context.Context, in model.ChangeListQuery) (*model.ChangeListResponse, error) {
	out := &model.ChangeListResponse{Items: []model.ChangeItem{}}

	if kinds := k8sKinds(in.Kinds); in.Kinds == nil || len(kinds) > 0 {
		eq := database.ChangeEventQuery{ClusterID: in.ClusterID, Since: in.From, Until: in.To, EntityKey: in.EntityKey, Kinds: kinds, Limit: in.Limit}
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
			out.Items = append(out.Items, eventItem(e, in.WithActor))
		}
	}

	// 方案的步骤：进入观察 = 方案执行，已改回 = 方案已改回；它们下发的指令不再另记一条「AtlHyper 下发的操作」
	planCmds := map[string]bool{}
	if q.plans != nil && wantsPlans(in.Kinds) {
		items, cmds, err := q.planItems(ctx, in)
		if err != nil {
			return nil, err
		}
		planCmds = cmds
		out.Items = append(out.Items, items...)
		out.Total += int64(len(items))
	}

	if wantsCommands(in.Kinds) {
		opts := database.CommandQueryOpts{ClusterID: in.ClusterID, Actions: command.WriteActions(), Since: in.From, Until: in.To, Limit: in.Limit}
		if in.EntityKey != "" {
			opts.TargetNamespace, opts.TargetKind, opts.TargetName = aiops.SplitEntityKey(in.EntityKey)
		}
		rows, err := q.commands.List(ctx, opts)
		if err != nil {
			return nil, fmt.Errorf("读指令历史: %w", err)
		}
		n, err := q.commands.Count(ctx, opts)
		if err != nil {
			return nil, fmt.Errorf("数指令历史: %w", err)
		}
		out.Total += n
		names := map[int64]string{}
		for _, c := range rows {
			if planCmds[c.CommandID] {
				out.Total--
				continue
			}
			out.Items = append(out.Items, q.commandItem(ctx, c, in.WithActor, names))
		}
	}

	sort.SliceStable(out.Items, func(i, j int) bool { return out.Items[i].At > out.Items[j].At })
	if len(out.Items) > in.Limit {
		out.Items = out.Items[:in.Limit]
	}
	return out, nil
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
		if k != changes.KindCommand && k != changes.KindPlanExecuted && k != changes.KindPlanRolledBack {
			out = append(out, k)
		}
	}
	return out
}

// planItems 窗口内方案的执行与改回；同时给出这些方案下发过的指令编号（指令那一路要去掉它们）
func (q *ChangeQuery) planItems(ctx context.Context, in model.ChangeListQuery) ([]model.ChangeItem, map[string]bool, error) {
	plans, err := q.plans.List(ctx, database.ActionPlanQuery{ClusterID: in.ClusterID})
	if err != nil {
		return nil, nil, fmt.Errorf("读方案: %w", err)
	}
	items := []model.ChangeItem{}
	cmds := map[string]bool{}
	for _, p := range plans {
		if in.EntityKey != "" && p.TargetKey != in.EntityKey {
			continue
		}
		steps, err := q.plans.Steps(ctx, p.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("读方案的步骤: %w", err)
		}
		var change struct {
			Kind string `json:"kind"`
		}
		_ = json.Unmarshal([]byte(p.ChangeJSON), &change)
		detail, _ := json.Marshal(map[string]string{"planId": p.ID, "change": change.Kind})
		executed := false
		for _, st := range steps {
			if st.CommandID != "" {
				cmds[st.CommandID] = true
			}
			if st.At.Before(in.From) || !st.At.Before(in.To) {
				continue
			}
			item := model.ChangeItem{At: database.Stamp(st.At), Entity: changeEntity(p.TargetKey), Detail: detail, Source: changes.SourceAtlHyper}
			switch {
			case st.Status == "watching" && !executed:
				executed = true
				item.ID, item.Kind = "plan:"+p.ID+":executed", changes.KindPlanExecuted
				if in.WithActor {
					item.Actor = p.ApprovedBy
				}
			case st.Status == "rolled_back":
				item.ID, item.Kind = "plan:"+p.ID+":rolled_back", changes.KindPlanRolledBack
			default:
				continue
			}
			items = append(items, item)
		}
	}
	return items, cmds, nil
}

func wantsPlans(kinds []string) bool {
	if kinds == nil {
		return true
	}
	for _, k := range kinds {
		if k == changes.KindPlanExecuted || k == changes.KindPlanRolledBack {
			return true
		}
	}
	return false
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
		Detail: json.RawMessage(e.Detail), Source: e.Source,
	}
	if !json.Valid(item.Detail) {
		item.Detail = json.RawMessage("{}")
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
		Detail: detail, Source: changes.SourceAtlHyper,
	}
	if withActor && c.UserID > 0 && q.users != nil {
		name, ok := names[c.UserID]
		if !ok {
			if u, err := q.users.GetByID(ctx, c.UserID); err == nil && u != nil {
				name = u.Username
			}
			names[c.UserID] = name
		}
		item.Actor = name
	}
	return item
}

func changeEntity(key string) model.ChangeEntity {
	ns, kind, name := aiops.SplitEntityKey(key)
	return model.ChangeEntity{Key: key, Kind: kind, Namespace: ns, Name: name}
}
