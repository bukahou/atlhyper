package alert

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// MissedListed 断着的时候坏过又好了的，最多写几个
const MissedListed = 3

// withMissed 「监控数据又有了；断着的时候 catalog 失败过 25 分钟，已经好了」；没有的原样
func (f *SummaryFacts) withMissed(c *wording.Copy, back string) string {
	if len(f.Missed) == 0 {
		return back
	}
	each := make([]string, len(f.Missed))
	for i, m := range f.Missed {
		_, _, name := aiops.SplitEntityKey(m.Subject)
		each[i] = wording.Fill(c.Timed.MissedKinds[string(m.Kind)], "name", name, "n", m.Minutes)
	}
	list, sentence := strings.Join(each, c.Words.ListSeparator), c.Timed.MissedMany
	switch {
	case f.Count > len(f.Missed):
		list = wording.Fill(c.OneCause.Listed, "list", list, "n", f.Count)
	case len(f.Missed) == 1:
		sentence = c.Timed.MissedOne
	}
	return wording.Fill(sentence, "back", back, "list", list)
}
