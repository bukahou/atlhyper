package aiops

// 组员页顶上那一行的说法（IncidentRootNote.Code）
const (
	RootNoteUnder         = "under"          // 两起都还在进行：这一起归在源头下
	RootNoteRootRecovered = "root_recovered" // 源头已恢复、这一起还在进行
	RootNoteWasUnder      = "was_under"      // 这一起已恢复：曾归到源头下
)

// IncidentRootNote 这一起归到了哪个拓扑源头下（与详情的 root 同一份：曾经归到过的都算，解除了也算），
// 说法按两起现在的状态由后端定，页面只按码取文字、按 root 的路径画「经 …」
type IncidentRootNote struct {
	Code            string `json:"code"`
	RootIncidentID  string `json:"rootIncidentId"`
	RootSubjectName string `json:"rootSubjectName"`
}

func liveState(s EntityState) bool { return s == StateWarning || s == StateIncident }

// RootNoteOf 组员页顶上那一行；没有归到过源头下（含源头自己）、源头读不到时为 nil
func RootNoteOf(d *IncidentDetail) *IncidentRootNote {
	if d == nil || d.Root == nil {
		return nil
	}
	note := &IncidentRootNote{Code: RootNoteWasUnder, RootIncidentID: d.Root.IncidentID, RootSubjectName: d.Root.SubjectName}
	switch {
	case liveState(d.State) && liveState(d.Root.State):
		note.Code = RootNoteUnder
	case liveState(d.State):
		note.Code = RootNoteRootRecovered
	}
	return note
}
