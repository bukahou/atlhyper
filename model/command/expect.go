package command

// TargetExpect 写指令期望改的对象：Master 下发时按它核对过的快照填，执行方写之前读一次对象比对（执行方自己守门）。
// 两项都可以不带（旧版 Agent 的快照不报 generation、改版前的方案没记 UID）：不带的那一项不比。
type TargetExpect struct {
	// UID 对象的 UID（同名删掉重建后不同）
	UID string `json:"uid,omitempty"`
	// Generation 对象的 metadata.generation（只在设定变化时加一，状态变化不加；HPA 改副本数也算设定变化）。
	// ⛔ 不带 resourceVersion：它随每次状态更新变，主控拿快照里的来比会把正常的写指令误拒。执行方自己读到、紧接着写的那一次才用它
	// （见 Agent 的 guardedPatch）
	Generation *int64 `json:"generation,omitempty"`
}

// Mismatch 对象现在的 UID 与 generation 不是期望的那一个时给出失败类别，是时为空串：
// UID 不同 → CodeTargetReplaced（先比，重建的对象 generation 从头算，比 generation 没有意义）；
// generation 不同 → CodeTargetChanged
func (e *TargetExpect) Mismatch(uid string, generation int64) string {
	if e == nil {
		return ""
	}
	if e.UID != "" && e.UID != uid {
		return CodeTargetReplaced
	}
	if e.Generation != nil && *e.Generation != generation {
		return CodeTargetChanged
	}
	return ""
}

// IsZero 什么都没带（不核对）
func (e *TargetExpect) IsZero() bool { return e == nil || (e.UID == "" && e.Generation == nil) }
