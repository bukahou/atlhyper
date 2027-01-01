package cogroup

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// one_cause.go 一个原因弄坏一片的几种（detect/aiops/onecause 判）：同一分钟一起坏的、共同的入口、共同的数据库或外部地址。
// 这里只记着它们属于哪一组；共同的那一处写在规则里（种类|命名空间|名字；数据库没有命名空间，中间写要带上的地址），随事件落库

const (
	togetherPrefix   = "together:"   // 同一分钟一起坏的；后面是它们共同的那一处，说不出为空
	entryPrefix      = "entry:"      // 共同的入口；后面是那个组件
	dependencyPrefix = "dependency:" // 共同的数据库、外部地址
	sharedSep        = "|"
	// oneCauseWait 合成之后代表的自动调查再等这么久：一起坏的还在陆续看出来
	oneCauseWait = time.Minute
)

var oneCausePrefix = map[string]string{
	model.CoGroupKindTogether: togetherPrefix, model.CoGroupKindEntry: entryPrefix, model.CoGroupKindDependency: dependencyPrefix,
}

// OneCauseRule 合成的一件记成什么规则；shared 是共同的那一处，说不出为 nil
func OneCauseRule(kind string, shared *aiops.SharedObject) string {
	prefix := oneCausePrefix[kind]
	if prefix == "" || shared == nil {
		return prefix
	}
	between := shared.Namespace
	if shared.Kind == aiops.SharedDatabase {
		between = shared.Address
	}
	return prefix + strings.Join([]string{shared.Kind, between, shared.Name}, sharedSep)
}

// IsOneCauseRule 是不是一个原因弄坏一片的那几种
func IsOneCauseRule(rule string) bool { return oneCauseKind(rule) != "" }

func oneCauseKind(rule string) string {
	for kind, prefix := range oneCausePrefix {
		if strings.HasPrefix(rule, prefix) {
			return kind
		}
	}
	return ""
}

// SharedOf 规则里写的共同的那一处；没有、不是这几种规则为 nil。除了「同一分钟一起坏的」，那一处就是源头
func SharedOf(rule string) *aiops.SharedObject {
	kind := oneCauseKind(rule)
	parts := strings.SplitN(strings.TrimPrefix(rule, oneCausePrefix[kind]), sharedSep, 3)
	if kind == "" || len(parts) != 3 || parts[2] == "" {
		return nil
	}
	shared := &aiops.SharedObject{Kind: parts[0], Name: parts[2], Source: kind != model.CoGroupKindTogether}
	if shared.Kind == aiops.SharedDatabase {
		shared.Address = parts[1]
	} else {
		shared.Namespace = parts[1]
	}
	return shared
}

// OneCauseRuleOf 一组里各起存下的规则里，一个原因弄坏一片的那一条：合成之后又看出别处也一起坏的，以「同一分钟一起坏的」为准；没有为空串
func OneCauseRuleOf(rules []string) string {
	found := ""
	for _, rule := range rules {
		switch oneCauseKind(rule) {
		case "":
		case model.CoGroupKindTogether:
			return rule
		default:
			found = rule
		}
	}
	return found
}

// Member 一起事件现在在哪一组、按什么规则归的；不在组里都为空
func (t *Tracker) Member(incidentID string) (groupID, rule string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	groupID = t.groupOf[incidentID]
	return groupID, t.ruleOf[groupID]
}

// GroupMembers 现在在这一组里的几起（没关闭的），按事件号排；还在坏的之外也有正在恢复的
func (t *Tracker) GroupMembers(groupID string) (ids []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, group := range t.groupOf {
		if group == groupID {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Gather 把这几起归进 groupID 这一组（原来在别的组的改过来），返回这次改了的；规则变了的，这几起都算改了
func (t *Tracker) Gather(groupID, rule string, members []string, now time.Time) (changed []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	same := t.ruleOf[groupID] == rule
	for _, id := range members {
		if same && t.groupOf[id] == groupID {
			continue
		}
		t.groupOf[id] = groupID
		changed = append(changed, id)
	}
	if !same {
		t.ruleOf[groupID], t.repAt[groupID] = rule, now
	}
	if len(changed) == 0 {
		return nil
	}
	for _, list := range t.recent { // 之后同一条检测再开的，照样跟着进这一组
		for _, o := range list {
			if slices.Contains(members, o.IncidentID) {
				o.GroupID = groupID
			}
		}
	}
	return changed
}
