package diskhealth

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/anatol/smart.go"
)

func funcPC(f any) uintptr { return reflect.ValueOf(f).Pointer() }

type statistics map[int]uint64

func (s statistics) Get(offset int) (uint64, bool) { value, ok := s[offset]; return value, ok }

func identity(model string) *smart.AtaIdentifyDevice {
	id := &smart.AtaIdentifyDevice{CommandsEnabled1: smartFeature, Capabilities: [2]uint16{0x200}, CapacityLba28: 1}
	swapped := func(into []byte, text string) { // 规范：每两个字节是反着放的
		for i := range into {
			into[i] = ' '
		}
		for i := range len(text) {
			into[i^1] = text[i]
		}
	}
	swapped(id.ModelNumberRaw[:], model)
	swapped(id.SerialNumberRaw[:], fakeSerial)
	return id
}

type attr = smart.AtaSmartAttr

func page(attrs ...attr) *smart.AtaSmartPage {
	out := &smart.AtaSmartPage{Attrs: map[uint8]attr{}}
	for _, a := range attrs {
		out.Attrs[a.Id] = a
	}
	return out
}

const gib = 1 << 30

func ssd(bytes, written uint64) drive {
	return drive{Disk: Disk{Device: "sda", Kind: SSD, Bytes: bytes}, written: written}
}

func TestATAHealth(t *testing.T) {
	count := smart.AtaDeviceAttributeTypeRaw48
	for name, c := range map[string]struct {
		drive   drive
		answers ataAnswers
		want    string
	}{
		"固态盘，统计与属性都有时信统计": {ssd(256*gib, 0), ataAnswers{identity: identity("EXAMPLE SSD 256"),
			attributes: page(attr{Id: 177, Current: 60, Name: "Wear_Leveling_Count"}, attr{Id: 241, Current: 99, Name: "Total_LBAs_Written", ValueRaw: 9}),
			statistics: statistics{smart.AtaStatPercentageUsedEndurance: 12, smart.AtaStatLogicalSectorsWritten: 2_000_000, smart.AtaStatPowerOnHours: 0}},
			`{"enduranceUsed":0.12,"bytesWritten":1024000000,"powerOnHours":0}`},
		"固态盘，只有各家自己的属性": {ssd(256*gib, gib), ataAnswers{identity: identity("EXAMPLE SSD 256"),
			attributes: page(attr{Id: 5, Type: smart.AtaDeviceAttributeTypeRaw16OptRaw16, ValueRaw: 7<<16 | 3}, attr{Id: 194, Name: "Temperature_Celsius", Type: smart.AtaDeviceAttributeTypeTempMinMax, ValueRaw: 41},
				attr{Id: 202, Current: 95, Name: "Percent_Lifetime_Remain", ValueRaw: 5}, attr{Id: 241, Name: "Host_Writes_GiB", ValueRaw: 5000})},
			`{"enduranceUsed":0.05,"bytesWritten":5368709120000,"celsius":41,"reallocated":3}`},
		"磨损的那一格不像百分数：不知道，不是 0": {ssd(256*gib, 0), ataAnswers{identity: identity("EXAMPLE SSD 256"),
			attributes: page(attr{Id: 177, Current: 200, Name: "Wear_Leveling_Count"}, attr{Id: 173, Current: 100, Name: "Average_Erase_Count"})}, `{}`},
		"写的比开机以来还少：单位不对，不知道": {ssd(256*gib, 600*gib), ataAnswers{identity: identity("EXAMPLE SSD 256"),
			attributes: page(attr{Id: 241, Name: "Total_LBAs_Written", ValueRaw: 1200})}, `{}`},
		"机械盘，有读不出的，有一项低过了线": {drive{Disk: Disk{Device: "sdb", Kind: HDD, Bytes: 8000 * gib}}, ataAnswers{identity: identity("EXAMPLE HDD 8T"),
			attributes: page(attr{Id: 5, Flags: prefailure, Current: 5, Type: count, ValueRaw: 1200}, attr{Id: 177, Current: 60, Name: "Wear_Leveling_Count"},
				attr{Id: 197, Current: 100, Type: count, ValueRaw: 8}, attr{Id: 198, Current: 100, Type: count, ValueRaw: 1 << 47}),
			thresholds: &smart.AtaSmartThresholdsPage{Thresholds: map[uint8]uint8{5: 10}}},
			`{"failing":["below_threshold"],"reallocated":1200,"pending":8}`},
		"低过线的只是旧了，不是要坏": {drive{Disk: Disk{Device: "sdb", Kind: HDD, Bytes: 8000 * gib}}, ataAnswers{identity: identity("EXAMPLE HDD 8T"),
			attributes: page(attr{Id: 9, Current: 1}), thresholds: &smart.AtaSmartThresholdsPage{Thresholds: map[uint8]uint8{9: 1}}}, `{}`},
		"盘不认得，库当成答了一片零": {ssd(gib, 0), ataAnswers{identity: &smart.AtaIdentifyDevice{}, attributes: page()}, string(Refused)},
		"SMART 关着": {ssd(gib, 0), ataAnswers{identity: func() *smart.AtaIdentifyDevice { id := identity("X"); id.CommandsEnabled1 = 0; return id }(), attributes: page()}, string(SMARTOff)},
		"一项属性都没有":  {ssd(gib, 0), ataAnswers{identity: identity("X"), attributes: page()}, string(Refused)},
	} {
		health, reason := c.answers.health(c.drive)
		got := string(reason)
		if health != nil {
			content, _ := json.Marshal(health)
			got = string(content)
		}
		if got != c.want {
			t.Errorf("%s：\n得到 %s\n应为 %s", name, got, c.want)
		}
	}
}

func TestNVMeHealth(t *testing.T) {
	u := func(n uint64) smart.Uint128 { return smart.Uint128{Val: [2]uint64{n}} }
	good := smart.NvmeSMARTLog{Temperature: 273 + 38, AvailSpare: 100, SpareThresh: 10, PercentUsed: 3, DataUnitsWritten: u(40_000_000), DataUnitsRead: u(10), PowerOnHours: u(9000)}
	bad := good
	bad.CritWarning, bad.AvailSpare, bad.PercentUsed, bad.MediaErrors = 1<<0|1<<1|1<<2|1<<3, 4, 130, u(12)
	for name, c := range map[string]struct {
		log  smart.NvmeSMARTLog
		want string
	}{
		"好的":           {good, `{"enduranceUsed":0.03,"bytesWritten":20480000000000,"bytesRead":5120000,"powerOnHours":9000,"celsius":38,"spareLeft":1,"spareLimit":0.1,"uncorrectable":0}`},
		"坏的，太热的那一位不算坏": {bad, `{"failing":["spare_low","unreliable","read_only"],"enduranceUsed":1.3,"bytesWritten":20480000000000,"bytesRead":5120000,"powerOnHours":9000,"celsius":38,"spareLeft":0.04,"spareLimit":0.1,"uncorrectable":12}`},
		"云上的盘答一整页零":    {smart.NvmeSMARTLog{}, string(Refused)},
	} {
		health, reason := nvmeHealth(&c.log)
		got := string(reason)
		if health != nil {
			content, _ := json.Marshal(health)
			got = string(content)
		}
		if got != c.want {
			t.Errorf("%s：\n得到 %s\n应为 %s", name, got, c.want)
		}
	}
}
