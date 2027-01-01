package alert

import (
	"math"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// silentMachines 说的是机器没有声音了时给出是哪几台；别的为 nil
func (f *SummaryFacts) silentMachines() *aiops.SilentMachines {
	if f.Detector == nil || f.Detector.Key != aiops.DetectorMachineSilent {
		return nil
	}
	if f.Detector.Silent == nil { // 主控重启之后、关闭时：只知道领头的是哪一台
		return &aiops.SilentMachines{Names: []string{f.Detector.Target}, Count: 1}
	}
	return f.Detector.Silent
}

// machinesQuiet 哪几台、多久了、多半为什么
func (f *SummaryFacts) machinesQuiet(c *wording.Copy, m *aiops.SilentMachines) string {
	t := &c.Machine
	last, span, disk := "", "", ""
	if !m.LastSeenAt.IsZero() {
		last = wording.Fill(t.Last, "at", m.LastSeenAt.Format(wording.ShortTime))
	}
	if !m.Since.IsZero() && f.At.After(m.Since) {
		span = wording.Fill(t.For, "time", c.Duration(f.At.Sub(m.Since)))
	}
	if m.DiskPct != nil {
		disk = wording.Fill(t.Disk, "n", int(math.Round(*m.DiskPct)))
	}
	names := strings.Join(m.Names, t.Separator)
	if m.Count > len(m.Names) {
		names = wording.Fill(t.More, "names", names, "n", m.Count)
	}
	switch {
	case m.Count > 1 && m.All:
		return joined(c, wording.Fill(t.TogetherN, "n", m.Count), span, t.CommonCause)
	case m.Count > 1:
		return joined(c, wording.Fill(t.Together, "names", names), span, t.SharedCause)
	}
	return joined(c, last, span, t.Why, disk)
}
