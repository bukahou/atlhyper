package alert

import (
	"math"
	"strconv"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// containerNow 外面的机器上的容器停了：什么时候停的、停之前开了多久
func containerNow(c *wording.Copy, s *aiops.ContainerTrouble) string {
	at, ran := "", ""
	if !s.Since.IsZero() {
		at = wording.Fill(c.MachineContainer.StoppedAt, "at", s.Since.Format(wording.ShortTime))
	}
	if s.RanFor > 0 {
		ran = wording.Fill(c.MachineContainer.Ran, "time", c.Duration(seconds(s.RanFor)))
	}
	return joined(c, at, ran)
}

// diskNow 一块盘快满了：还剩多少，照现在的速度几天后满
func diskNow(c *wording.Copy, d *aiops.DiskTrouble) string {
	if d.TotalBytes <= 0 {
		return "" // 主控重启之后只记得是哪一块
	}
	left := wording.Fill(c.Disk.Left, "left", wording.SizeText(d.LeftBytes), "pct", strconv.FormatFloat(math.Round(d.LeftPct*10)/10, 'f', -1, 64))
	days := ""
	if d.Days != nil {
		days = wording.Fill(c.Disk.Days, "n", strconv.Itoa(max(1, int(math.Round(*d.Days)))))
	}
	return joined(c, left, days)
}

// machineItemOver 机器上的一样东西、集群里的一套中间件的事结束了：好了，或不是因为好了才结束的；说的不是这些时为空
func (f *SummaryFacts) machineItemOver(c *wording.Copy) string {
	over := f.Detector.MachineItemOver()
	switch {
	case f.Detector.ContainerOf() != nil:
		return pick(over, c.MachineContainer.Quiet, c.MachineContainer.Gone, c.MachineContainer.Again)
	case f.Detector.DiskOf() != nil:
		return pick(over, c.Disk.Freed, c.Disk.Gone, c.Disk.Freed)
	case f.Detector.HardwareOf() != nil:
		return pick(over, c.Hardware.Off, c.Hardware.Gone, c.Hardware.Back)
	case f.Detector.MiddlewareOf() != nil:
		return pick(over, c.Middleware.Off, c.Middleware.Gone, c.Middleware.Back)
	case f.Detector.ScriptOf() == nil:
		return ""
	case f.Detector.Key == aiops.DetectorScriptLate:
		return pick(over, c.Script.Quiet, c.Script.Gone, c.Script.RanAgain)
	}
	return pick(over, c.Script.Quiet, c.Script.Gone, c.Script.Again)
}

func pick(over, quiet, gone, well string) string {
	switch over {
	case aiops.ItemOverQuiet:
		return quiet
	case aiops.ItemOverGone:
		return gone
	}
	return well
}
