// 交初步看法时不许出现的内部叫法，从这一次的证据里取
package investigation

import (
	"slices"

	"AtlHyper/atlhyper_master/investigate/investigation/report"
)

// internalWordsOf 从证据里取；toolName 是交结果的工具自己的名字
func internalWordsOf(ev *incidentEvidence, toolName string) report.InternalWords {
	w := report.InternalWords{Words: []string{toolName, ev.incident.ID}}
	for _, list := range [][]string{{ev.incident.Subject, ev.incident.RootCause}, entityKeysOf(ev)} {
		for _, key := range list {
			if key != "" && !slices.Contains(w.Keys, key) {
				w.Keys = append(w.Keys, key)
			}
		}
	}
	slices.SortFunc(w.Keys, func(a, b string) int { return len(b) - len(a) }) // 长的先换：短的可能是它的一段
	for _, list := range [][]string{fingerprintsOf(ev), incidentIDsOf(ev)} {
		w.Words = append(w.Words, list...)
	}
	return w
}

func entityKeysOf(ev *incidentEvidence) []string {
	keys := make([]string, 0, len(ev.entities))
	for _, m := range ev.entities {
		keys = append(keys, m.EntityKey)
	}
	return keys
}

func fingerprintsOf(ev *incidentEvidence) []string {
	var out []string
	if fp := conditionFingerprint(ev.conditionTarget); fp != "" {
		out = append(out, fp)
	}
	if ev.code != nil {
		for _, f := range ev.code.findings {
			out = append(out, f.fingerprint)
		}
	}
	return out
}

func incidentIDsOf(ev *incidentEvidence) []string {
	var out []string
	for _, inc := range slices.Concat(ev.historical, ev.concurrent, ev.coGroup) {
		out = append(out, inc.ID)
	}
	return out
}
