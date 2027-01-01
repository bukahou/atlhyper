// atlhyper_master_v2/notifier/pipeline/cogroup_view.go
// 一组这一轮的样子（算出组的那一条要用的），与组员变化的入队
package pipeline

import (
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// SubmitCoGroupMember 提交一条组员变化：member 归进 group（同一时刻一起出问题的一组）。只做入队
func (p *AlertPipeline) SubmitCoGroupMember(member, group, representative, subject, rule string) bool {
	return p.offer(submission{coMember: &coMemberUpdate{member: member, group: group, representative: representative, subject: subject, rule: rule}})
}

// SubmitCoGroupMemberClosed 提交「组员的事件关闭了」：这一组整个收尾后组员表里清掉。只做入队
func (p *AlertPipeline) SubmitCoGroupMemberClosed(member, group string) bool {
	return p.offer(submission{coMember: &coMemberUpdate{member: member, group: group, closed: true}})
}

// coGroupView 一组这一轮的样子
type coGroupView struct {
	fingerprint string
	subjects    map[string]string // 组员告警指纹 → 主体（没有告警的组员也在）
	firing      []*alertState
	replicas    bool                 // 同一组副本先后出同样的事（风险状态机开的）
	node        string               // 节点不就绪或重启时出的事：哪台节点；其余为空串
	release     *aiops.SyncedRelease // 同一次发布带出的：哪一次发布；其余为 nil
	// oneCause 一个原因弄坏一片的哪一种（model.CoGroupKind*）、按什么规则、共同的那一处；其余为空（见 one_cause.go）
	oneCause, rule string
	shared         *aiops.SharedObject
	// parties 一个原因弄坏一片的：真的坏了的各处（describeParties 写上）；call 共同的数据库、外部地址现在怎样，说不出为 nil
	parties groupParties
	call    *alert.GroupCall
	// signal / reason 节点组：代表那一起出的什么问题（与单起事件的标题同一对）；还不知道为空串
	signal, reason string
}

// coGroupTargets 组里各起的对象（外部探测写域名，其余写主体的实体键），按名字排
func (p *AlertPipeline) coGroupTargets(g *coGroupView) []string {
	out := make([]string, 0, len(g.subjects))
	for member, name := range g.subjects {
		if state := p.alerts[member]; state != nil && state.alert.Details[alert.DetailProbeHost] != "" {
			name = state.alert.Details[alert.DetailProbeHost]
		}
		if name == "" {
			name = strings.TrimPrefix(member, alert.IncidentFingerprint(""))
		}
		out = append(out, name)
	}
	sort.Slice(out, func(i, j int) bool { return aiops.DescribeEntity(out[i]) < aiops.DescribeEntity(out[j]) })
	return out
}

// withDetail 改一项详情（复制一份，不改传入的）
func withDetail(details map[string]string, key, value string) map[string]string {
	out := make(map[string]string, len(details)+1)
	for k, v := range details {
		out[k] = v
	}
	out[key] = value
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
