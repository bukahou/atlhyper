package query

import (
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
)

// hardwareIssues 从各节点的硬件格里挑出要注意的项，并数一共判定了多少项
func hardwareIssues(rows []model.HardwareRow) ([]model.HardwareIssue, int) {
	issues := []model.HardwareIssue{}
	checks := 0
	for i := range rows {
		r := &rows[i]
		add := func(part string, status model.HardwareStatus, value *float64, unit, device string) {
			checks++
			if status == model.HardwareWarn || status == model.HardwareCrit {
				issues = append(issues, model.HardwareIssue{NodeName: r.NodeName, Part: part, Status: status, Value: value, Unit: unit, Device: device})
			}
		}
		num := func(v float64) *float64 { v = round1(v); return &v }
		if c := r.DiskAwait; c != nil {
			add(model.HardwarePartDiskAwait, c.Status, num(c.ValueMs), "ms", c.Device)
		}
		for _, t := range []struct {
			part string
			cell *model.HardwareTempCell
		}{{model.HardwarePartCPUTemp, r.CPUTemp}, {model.HardwarePartDiskTemp, r.DiskTemp}, {model.HardwarePartOtherTemp, r.OtherTemp}} {
			if t.cell != nil {
				add(t.part, t.cell.Status, num(t.cell.Value), "celsius", t.cell.Label)
			}
		}
		if c := r.Undervolt; c != nil {
			add(model.HardwarePartUndervolt, c.Status, nil, "", "")
		}
		if c := r.Fan; c != nil {
			var rpm *float64
			unit := ""
			if c.RPM != nil {
				rpm, unit = num(*c.RPM), "rpm"
			}
			add(model.HardwarePartFan, c.Status, rpm, unit, "")
		}
		if c := r.CPUFreq; c != nil {
			add(model.HardwarePartCPUFreq, c.Status, num(c.RatioPct), "percent", "")
		}
	}
	sort.SliceStable(issues, func(i, j int) bool {
		return issues[i].Status == model.HardwareCrit && issues[j].Status != model.HardwareCrit
	})
	return issues, checks
}
