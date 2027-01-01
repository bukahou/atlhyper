package infra

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
)

// hardwareIssues 从各节点的硬件格里挑出要注意的项，并数一共判定了多少项
func hardwareIssues(rows []model.HardwareRow) ([]model.HardwareIssue, int) {
	issues := []model.HardwareIssue{}
	checks := 0
	for i := range rows {
		r := &rows[i]
		add := func(part string, status model.HardwareStatus, value *float64, unit, device string) {
			if status == model.HardwareUnknown { // 有读数、没有可靠的线：不算查过
				return
			}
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
			if t.cell == nil {
				continue
			}
			before := len(issues)
			add(t.part, t.cell.Status, num(t.cell.Value), "celsius", t.cell.Label)
			if len(issues) > before {
				issues[before].AboveOthers = aboveOthers(rows, i, t.part)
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

// tempCellOf 这台节点这种部件的温度
func tempCellOf(r *model.HardwareRow, part string) *model.HardwareTempCell {
	switch part {
	case model.HardwarePartCPUTemp:
		return r.CPUTemp
	case model.HardwarePartDiskTemp:
		return r.DiskTemp
	default:
		return r.OtherTemp
	}
}

// aboveOthers rows[at] 的这种温度比别的节点（中间那个）高多少度；不高、没有别的节点可比时为 nil
func aboveOthers(rows []model.HardwareRow, at int, part string) *float64 {
	var others []float64
	for i := range rows {
		if c := tempCellOf(&rows[i], part); c != nil && i != at {
			others = append(others, c.Value)
		}
	}
	if len(others) == 0 {
		return nil
	}
	sort.Float64s(others)
	middle := others[len(others)/2]
	if len(others)%2 == 0 {
		middle = (others[len(others)/2-1] + middle) / 2
	}
	if diff := round1(tempCellOf(&rows[at], part).Value - middle); diff > 0 {
		return &diff
	}
	return nil
}
