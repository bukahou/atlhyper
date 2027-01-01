package aiops

import "encoding/json"

// incident_what_stored.go 事后再写时用的「出了什么事」：说恢复的那一句、存进库里的

// WhatTold 同 WhatOf，事后再写时用：数已经回到平时以内的（说恢复的那一刻）不写数
func WhatTold(h *Happened) *IncidentWhat {
	w := WhatOf(h)
	if w != nil && w.Number.backToUsual() {
		w.Number.Now, w.Number.Times = nil, 0
	}
	return w
}

// JSON 存库用；nil 为空串
func (w *IncidentWhat) JSON() string {
	if w == nil {
		return ""
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ParseIncidentWhat 读回存着的；空串、读不了的为 nil
func ParseIncidentWhat(stored string) *IncidentWhat {
	w := &IncidentWhat{}
	if stored == "" || json.Unmarshal([]byte(stored), w) != nil || w.Kind == "" {
		return nil
	}
	return w
}
