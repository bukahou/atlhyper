package query

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// AtlHyper 自己的设置改了：出处只有审计记录（不另存一份）。这里决定哪几类设置进时间线、各关联哪种对象。
//
// 访客（0 级）只看到什么时候、哪一类设置、关联哪个对象、改的是新建 / 修改 / 删除 / 启停；
// 谁改的、前后的值、自定告警条件的名字只给有审计权限的人（同一个接口里按权限裁）

// 设置的种类（详情的 setting）
const (
	SettingProbe          = "probe"
	SettingSLOTarget      = "slo_target"
	SettingAlertCondition = "alert_condition"
	SettingDetector       = "detector"
	SettingAIAutonomy     = "ai_autonomy"
	// SettingAIWritingLanguage 后台调查与复盘的写作语言
	SettingAIWritingLanguage = "ai_writing_language"
)

// 设置的修改是什么（详情的 op）
const (
	SettingOpCreate  = "create"
	SettingOpUpdate  = "update"
	SettingOpDelete  = "delete"
	SettingOpEnable  = "enable"
	SettingOpDisable = "disable"
)

// settingKinds 审计资源 → 设置的种类、关联对象的类型（实体键 _cluster/<类型>/<名字>）
var settingKinds = map[string]struct{ setting, entityKind string }{
	database.AuditResourceProbeTarget:       {SettingProbe, "host"},
	database.AuditResourceSLOTarget:         {SettingSLOTarget, "host"},
	database.AuditResourceAlertCondition:    {SettingAlertCondition, "alert_condition"},
	database.AuditResourceDetector:          {SettingDetector, "detector"},
	database.AuditResourceAIAutonomy:        {SettingAIAutonomy, "setting"},
	database.AuditResourceAIWritingLanguage: {SettingAIWritingLanguage, "setting"},
}

// globalSettingResources 不分集群的设置（审计里没有集群），每个集群的时间线都列
var globalSettingResources = []string{database.AuditResourceDetector, database.AuditResourceAIAutonomy, database.AuditResourceAIWritingLanguage}

// isSettingEntity 对象是不是设置关联的那几种（入口的域名、告警条件、自带检测、不分对象的设置）
func isSettingEntity(entityKey string) bool {
	if entityKey == "" {
		return false
	}
	_, kind, _ := aiops.SplitEntityKey(entityKey)
	for _, k := range settingKinds {
		if k.entityKind == kind {
			return true
		}
	}
	return false
}

// settingResourcesFor 按对象筛时要看的审计资源与对象名；对象不是设置关联的那几种时返回 false（不列设置）
func settingResourcesFor(entityKey string) (resources []string, target string, ok bool) {
	if entityKey == "" {
		for res := range settingKinds {
			resources = append(resources, res)
		}
		sort.Strings(resources)
		return resources, "", true
	}
	_, kind, name := aiops.SplitEntityKey(entityKey)
	for res, k := range settingKinds {
		if k.entityKind == kind {
			resources = append(resources, res)
		}
	}
	sort.Strings(resources)
	if kind == "setting" { // 不分对象的设置：名字就是设置的种类
		for res, k := range settingKinds {
			if k.entityKind == "setting" && k.setting == name {
				return []string{res}, "", true
			}
		}
		return nil, "", false
	}
	return resources, name, len(resources) > 0
}

// settingItems 时间窗里设置的修改（成功的新建、修改、删除）
func (q *ChangeQuery) settingItems(ctx context.Context, in model.ChangeListQuery, fetch int) ([]model.ChangeItem, int64, error) {
	resources, target, ok := settingResourcesFor(in.EntityKey)
	if !ok {
		return nil, 0, nil
	}
	succeeded := true
	opts := database.AuditQueryOpts{
		Resources: resources, ClusterID: in.ClusterID, AlsoGlobal: globalSettingResources, TargetName: target,
		Kind: database.AuditKindOperation, Success: &succeeded, Since: in.From, Until: in.To.Add(-time.Second), Limit: fetch,
	}
	rows, err := q.audit.List(ctx, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("读设置的修改: %w", err)
	}
	total, err := q.audit.Count(ctx, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("数设置的修改: %w", err)
	}
	items := make([]model.ChangeItem, 0, len(rows))
	for _, row := range rows {
		item, err := q.settingItem(ctx, row, in.WithAudit)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, nil
}

func (q *ChangeQuery) settingItem(ctx context.Context, row *database.AuditLog, withAudit bool) (model.ChangeItem, error) {
	kind := settingKinds[row.Resource]
	name := ""
	if row.Target != nil {
		name = row.Target.Name
	}
	entityName := name
	if kind.entityKind == "setting" {
		entityName = kind.setting
	}
	body := bodyFields(row.RequestBody)
	detail := map[string]any{"setting": kind.setting, "op": row.Action}
	switch kind.setting {
	case SettingProbe, SettingSLOTarget:
		detail["host"] = name
	case SettingAlertCondition:
		detail["conditionId"] = name
	case SettingDetector:
		detail["detector"] = name
		if v, ok := body["enabled"]; ok {
			detail["op"] = map[bool]string{true: SettingOpEnable, false: SettingOpDisable}[string(v) == "true"]
		}
	}

	// 改前的值：同一个对象更早的一次修改的请求体（没有 = 默认值或已过保留期）。告警条件判「只改了启停」也要它
	var prev map[string]json.RawMessage
	needPrev := withAudit || (kind.setting == SettingAlertCondition && row.Action == SettingOpUpdate)
	if needPrev && row.Action != SettingOpCreate {
		p, err := q.previousSetting(ctx, row)
		if err != nil {
			return model.ChangeItem{}, err
		}
		prev = p
	}
	fields := diffFields(prev, body, row.Action == SettingOpDelete)
	if kind.setting == SettingAlertCondition && row.Action == SettingOpUpdate && prev != nil &&
		len(fields) == 1 && fields[0].Key == "enabled" {
		detail["op"] = map[bool]string{true: SettingOpEnable, false: SettingOpDisable}[fields[0].To == "true"]
	}

	item := model.ChangeItem{
		ID: "audit:" + strconv.FormatInt(row.ID, 10), At: database.Stamp(row.Timestamp), Kind: changes.KindSettingChanged,
		Entity: model.ChangeEntity{Key: aiops.EntityKey("", kind.entityKind, entityName), Kind: kind.entityKind, Name: entityName},
		Source: changes.SourceAtlHyper, Origin: changes.OriginAtlHyper,
	}
	if withAudit {
		item.Actor = row.Username
		detail["fields"] = fields
		if kind.setting == SettingAlertCondition {
			if n := textValue(firstNonNil(body["name"], prev["name"])); n != "" {
				detail["conditionName"] = n
			}
		}
	}
	item.Detail, _ = json.Marshal(detail)
	return item, nil
}

// previousSetting 同一个对象在这条之前最近一次成功修改的请求体；没有或解析不了时为 nil
func (q *ChangeQuery) previousSetting(ctx context.Context, row *database.AuditLog) (map[string]json.RawMessage, error) {
	if row.Target == nil || row.Target.Name == "" {
		if settingKinds[row.Resource].entityKind != "setting" { // 不分对象的设置按资源找
			return nil, nil
		}
	}
	succeeded := true
	opts := database.AuditQueryOpts{Resources: []string{row.Resource}, Kind: database.AuditKindOperation, Success: &succeeded,
		Until: row.Timestamp, Limit: 3}
	if row.Target != nil {
		opts.TargetName = row.Target.Name
	}
	rows, err := q.audit.List(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("读设置更早的修改: %w", err)
	}
	for _, r := range rows {
		if r.ID != row.ID && (r.Timestamp.Before(row.Timestamp) || r.ID < row.ID) {
			return bodyFields(r.RequestBody), nil
		}
	}
	return nil, nil
}

// bodyFields 请求体的顶层字段（审计存的是脱敏后的 JSON）；不是 JSON 对象时为 nil
func bodyFields(body string) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &m) != nil {
		return nil
	}
	return m
}

// diffFields 改了哪几项：有更早的值时只列变了的，没有时列这次给的全部（改前为 null）；删除不列。集群编号不算设置
func diffFields(prev, curr map[string]json.RawMessage, deleted bool) []model.SettingField {
	out := []model.SettingField{}
	if deleted {
		return out
	}
	keys := make([]string, 0, len(curr))
	for k := range curr {
		if k != "clusterId" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		to := textValue(curr[k])
		if prev == nil {
			out = append(out, model.SettingField{Key: k, To: to})
			continue
		}
		old, ok := prev[k]
		if ok && bytes.Equal(compactJSON(old), compactJSON(curr[k])) {
			continue
		}
		f := model.SettingField{Key: k, To: to}
		if ok {
			from := textValue(old)
			f.From = &from
		}
		out = append(out, f)
	}
	return out
}

// textValue 字符串原样，其余是紧凑的 JSON
func textValue(v json.RawMessage) string {
	if v == nil {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	return string(compactJSON(v))
}

func compactJSON(v json.RawMessage) []byte {
	var buf bytes.Buffer
	if json.Compact(&buf, v) != nil {
		return v
	}
	return buf.Bytes()
}

func firstNonNil(vs ...json.RawMessage) json.RawMessage {
	for _, v := range vs {
		if v != nil {
			return v
		}
	}
	return nil
}
