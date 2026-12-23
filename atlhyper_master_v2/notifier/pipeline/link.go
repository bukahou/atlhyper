// atlhyper_master_v2/notifier/pipeline/link.go
// 拓扑归并的抑制：受影响事件的告警在它归到的源头告警持续时不发；源头的消息带上影响范围
package pipeline

import "sort"

// linkUpdate 拓扑归并的关联变化：child 归到 root（root 为空 = 解除）。subject 是受影响事件的主体，用于源头消息的影响范围
type linkUpdate struct {
	child   string // 受影响事件的告警指纹
	root    string // 源头事件的告警指纹
	near    string // 源头早就开着时，与它前后脚坏的那个上游的告警指纹；没有为空
	subject string
}

// applyLink 记下或去掉一条关联
func (p *AlertPipeline) applyLink(update linkUpdate) {
	if update.root == "" {
		delete(p.inhibitors, update.child)
		return
	}
	p.inhibitors[update.child] = update
	p.rememberImpact(update)
	if update.near != "" { // 近处的那个替它说：它也写在那一条的影响范围里
		update.root = update.near
		p.rememberImpact(update)
	}
}

// impactedSubjects 归到这条告警下面的受影响主体（排序，结果稳定）。受影响事件不一定有告警（只到警告），所以从关联里取
func (p *AlertPipeline) impactedSubjects(rootFingerprint string) []string {
	var subjects []string
	for _, link := range p.inhibitors {
		if (link.root == rootFingerprint || link.near == rootFingerprint) && link.subject != "" {
			subjects = append(subjects, link.subject)
		}
	}
	sort.Strings(subjects)
	return subjects
}
