package aiops

import (
	"strconv"

	"AtlHyper/atlhyper_master_v2/wording"
)

// 自带检测「盘或内存要坏了」：一台节点或机器的盘、软 RAID、ZFS 的池、内存。一台一件，又多了一样不对都还是这一件

// DetectorHardwareFailing 与 model.DetectorKey 里的同一个值（model 引用本包，这里引不了它）
const DetectorHardwareFailing = "hardware_failing"

// 主体键里的类型：一台节点、一台外面的机器的盘与内存。名字就是机器的名字
const (
	EntityNodeHardware    = "node_hardware"
	EntityMachineHardware = "machine_hardware"
)

// HardwareTrouble 是哪台机器、哪几样不对
type HardwareTrouble struct {
	Host    string `json:"host"`
	Outside bool   `json:"outside"` // 不在 K8s 里的机器
	// Findings 要紧的在前；主控重启之后只记得是哪一台时为空
	Findings []HardwareFact `json:"findings"`
	// Over 不是因为好了才结束的：ItemOverQuiet（读不到它的盘了）、ItemOverGone（盘换掉了、机器没有了）
	Over string `json:"over,omitempty"`
}

// HardwareFact 一样不对。Part、Code 与两个数的意思照 model.HealthNote、model.HealthFinding
type HardwareFact struct {
	Part  string   `json:"part"`
	Name  string   `json:"name,omitempty"` // sda、md0、池的名字；内存没有
	Model string   `json:"model,omitempty"`
	Code  string   `json:"code"`
	Tone  string   `json:"tone"`
	Value *float64 `json:"value,omitempty"`
	From  *float64 `json:"from,omitempty"`
}

// HardwareOf 说的是一台机器的盘或内存时给出是哪一台、怎样了；别的为 nil
func (d *DetectorTrigger) HardwareOf() *HardwareTrouble {
	switch {
	case d == nil || d.Key != DetectorHardwareFailing:
		return nil
	case d.Hardware != nil:
		return d.Hardware
	}
	return &HardwareTrouble{Host: d.Target, Findings: []HardwareFact{}}
}

// TitleIn 是哪一台、最要紧的那一样
func (h *HardwareTrouble) TitleIn(c *wording.Copy) string {
	if len(h.Findings) == 0 {
		return c.Hardware.Title(h.Host, "", "", "")
	}
	f := &h.Findings[0]
	return c.Hardware.Title(h.Host, f.Part, f.Name, f.Code)
}

// hardwareMore 最要紧的那一样之外，最多再说几样
const hardwareMore = 2

// NotesIn 标题后面接的几段：最要紧的那一样的型号、多少、该做什么，另外还有哪几样
func (h *HardwareTrouble) NotesIn(c *wording.Copy) (notes []string) {
	for i := range h.Findings {
		f := &h.Findings[i]
		if i > 0 {
			notes = append(notes, wording.Fill(c.Hardware.Also, "item", c.Hardware.Item(f.Part, f.Name), "problem", c.Hardware.Problems[f.Code]))
		} else {
			if f.Model != "" {
				notes = append(notes, wording.Fill(c.Hardware.Model, "model", f.Model))
			}
			notes = append(notes, wording.Fill(c.Hardware.Notes[f.Code], "n", wholeNumber(f.Value), "from", wholeNumber(f.From)), c.Hardware.Todo[f.Code])
		}
		if i == hardwareMore {
			break
		}
	}
	if more := len(h.Findings) - 1 - hardwareMore; more > 0 {
		notes = append(notes, wording.Fill(c.Hardware.More, "n", more))
	}
	return notes
}

// wholeNumber 几个、几次、百分之几、几天：都说整数
func wholeNumber(v *float64) string {
	if v == nil {
		return "?"
	}
	return strconv.FormatFloat(*v, 'f', 0, 64)
}
