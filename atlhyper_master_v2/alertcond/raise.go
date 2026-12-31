package alertcond

import "AtlHyper/atlhyper_master_v2/aiops/severity"

// raise 这一轮多重：照那一项检测的，那样东西自己说得出时按它的。开着的一起只升不降；升了一档 raised 为真，before 是原来的
func (st *condState) raise(it builtinItem) (before string, raised bool) {
	now := it.spec.severity
	if it.item != nil && it.item.now != nil && it.item.now.Severity != "" {
		now = it.item.now.Severity
	}
	if st.phase == phaseIdle || st.severity == "" {
		st.severity = now
		return "", false
	}
	if before = st.severity; severity.AtLeast(before, now) {
		return before, false
	}
	st.severity = now
	return before, true
}
