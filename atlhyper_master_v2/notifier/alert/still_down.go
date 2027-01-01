package alert

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// minBlind 看不到的那一段不到这么久，不单独写
const minBlind = time.Minute

// CouldNotTell 这一句说的是不是「读不到数据，不知道好没好」
func (f *SummaryFacts) CouldNotTell() bool {
	return f != nil && f.Code == SummaryOverdue && f.Overdue != nil && f.Overdue.Reason == aiops.OverdueCannotTell
}

// SayStillDown 说过「不知道好没好」（previous）之后数据回来、还坏着：写上从什么时候坏到现在、哪一段看不到
func (a *Alert) SayStillDown(previous Alert, now time.Time) {
	if a.SummaryFacts == nil {
		return
	}
	facts := *a.SummaryFacts
	facts.Since = a.StartsAt
	if from := previous.SummaryFacts.BlindFrom; !from.IsZero() && now.Sub(from) >= minBlind {
		facts.BlindFrom, facts.BlindTo = from, now
	}
	a.Say(facts)
}

// stillDown 「数据回来了，还没好：…；从 … 坏到现在，… 到 … 读不到数据」
func (f *SummaryFacts) stillDown(c *wording.Copy) string {
	at := func(t time.Time) string {
		if t.Format(time.DateOnly) == f.Since.Format(time.DateOnly) { // 同一天的不重复写日期与时区
			return t.Format("15:04")
		}
		return t.Format(wording.ShortTime)
	}
	text := wording.Fill(c.Now.DataBack, "what", f.now(c), "since", f.Since.Format(wording.ShortTime))
	if !f.BlindTo.IsZero() {
		text += wording.Fill(c.Now.DataBackBlind, "from", at(f.BlindFrom), "to", at(f.BlindTo))
	}
	return text
}
