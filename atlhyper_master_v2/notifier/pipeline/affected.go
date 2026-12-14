// atlhyper_master_v2/notifier/pipeline/affected.go
// 被一起事件连带、自己没开事件的对象：只记下，源头那条的「影响范围」写上；不单独发、不参与抑制
package pipeline

import "time"

// affectedKeep 一起事件一直没有告警（只到警告）时，它的被连带对象记多久
const affectedKeep = 24 * time.Hour

// affectedUpdate 一起事件的被连带对象（这起事件进行期间记下的全部）
type affectedUpdate struct {
	root string // 事件的告警指纹
	keys []string
}

// affectedEntry 记下的被连带对象；seenAlert 这一起的告警出现过（告警不在了就不用再记）
type affectedEntry struct {
	keys      []string
	at        time.Time
	seenAlert bool
}

// SubmitAffected 提交一起事件的被连带对象。只做入队
func (p *AlertPipeline) SubmitAffected(root string, keys []string) bool {
	return p.offer(submission{affected: &affectedUpdate{root: root, keys: append([]string(nil), keys...)}})
}

func (p *AlertPipeline) applyAffected(update affectedUpdate) {
	p.rootAffected[update.root] = &affectedEntry{keys: update.keys, at: p.now(), seenAlert: p.alerts[update.root] != nil}
}

// affectedOf 这条告警的被连带对象；没有为 nil
func (p *AlertPipeline) affectedOf(fingerprint string) []string {
	if entry := p.rootAffected[fingerprint]; entry != nil {
		return entry.keys
	}
	return nil
}

// pruneRootAffected 告警出现过、现在不在了的，或一直没有告警、记得够久了的，去掉
func (p *AlertPipeline) pruneRootAffected() {
	now := p.now()
	for root, entry := range p.rootAffected {
		if p.alerts[root] != nil {
			entry.seenAlert = true
			continue
		}
		if entry.seenAlert || now.Sub(entry.at) > affectedKeep {
			delete(p.rootAffected, root)
		}
	}
}
