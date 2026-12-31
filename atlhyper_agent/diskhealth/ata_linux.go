package diskhealth

import (
	"slices"
	"strings"

	"github.com/anatol/smart.go"
)

// ataAnswers 一块 SATA 盘答的
type ataAnswers struct {
	identity   *smart.AtaIdentifyDevice
	attributes *smart.AtaSmartPage
	thresholds *smart.AtaSmartThresholdsPage // 没有给的为 nil
	statistics interface {                   // 规范里定好的那一份统计；很多盘没有
		Get(offset int) (uint64, bool)
	}
}

const (
	attrReallocated   = 5
	attrPending       = 197
	attrUncorrectable = 198

	smartFeature = 1 << 0 // IDENTIFY 第 82、85 个字里 SMART 的那一位
	prefailure   = 1 << 0 // 属性的标记：低过线就是要坏了，不只是旧了
	low16        = 1<<16 - 1
	mib          = 1 << 20
)

// 名字是库里按型号对出来的（smartmontools 的那张表），不是盘给的文字
var (
	// 归一化的值就是还剩百分之几
	attrsLifeLeft = []string{"Wear_Leveling_Count", "Media_Wearout_Indicator", "SSD_Life_Left", "SSD_Life_Left_Perc", "SSD_LifeLeft",
		"Percent_Lifetime_Remain", "Remaining_Lifetime_Perc", "Perc_Rated_Life_Remain", "Percent_Life_Remaining", "PCT_Life_Remaining",
		"SSD_Remaining_Life_Perc", "Life_Remaining_Percent", "Lifetime_Remaining", "Lifetime_Left", "DriveLife_Remaining", "Drive_Life_Remaining"}
	// 原始值就是用掉百分之几
	attrsLifeUsed = []string{"Percent_Lifetime_Used", "Perc_Rated_Life_Used", "Percent_Life_Used", "DriveLife_Used", "Drive_Life_Used"}
	// 原始值乘上这个是写了多少字节
	attrsWritten = map[string]uint64{"Total_LBAs_Written": sectorBytes, "Host_Writes_MiB": mib, "Host_Writes_32MiB": 32 * mib,
		"Host_Writes_GiB": 1024 * mib, "Lifetime_Writes_GiB": 1024 * mib, "Total_Writes_GiB": 1024 * mib}
	attrsTemperature = []string{"Temperature_Celsius", "Airflow_Temperature_Cel", "Temperature_Celsius_x10"} // 单位由库照型号换算
)

// health 换成我们要的几个数。同一样东西先信规范里定好的统计，没有再看各家自己的属性
func (a ataAnswers) health(d drive) (*Health, Reason) {
	if strings.Trim(a.identity.ModelNumber(), "\x00 ") == "" {
		return nil, Refused // 库把「盘不认得这条命令」当成答了一片零
	}
	if a.identity.CommandsEnabled1&smartFeature == 0 {
		return nil, SMARTOff
	}
	if len(a.attributes.Attrs) == 0 {
		return nil, Refused
	}
	attrs := a.attributes.Attrs
	sectors := d.Bytes / sectorBytes
	h := &Health{
		Reallocated:   sectorCount(attrs, attrReallocated, sectors),
		Pending:       sectorCount(attrs, attrPending, sectors),
		Uncorrectable: sectorCount(attrs, attrUncorrectable, sectors),
		PowerOnHours:  a.statistic(smart.AtaStatPowerOnHours),
	}
	_, _, logical, _, _ := a.identity.Capacity()
	h.BytesWritten = times(a.statistic(smart.AtaStatLogicalSectorsWritten), logical)
	h.BytesRead = times(a.statistic(smart.AtaStatLogicalSectorsRead), logical)
	if d.Kind == SSD {
		if used := a.statistic(smart.AtaStatPercentageUsedEndurance); used != nil {
			h.EnduranceUsed = percent(*used)
		}
	}
	for _, id := range sorted(attrs) {
		attr := attrs[id]
		if a.thresholds != nil && attr.Flags&prefailure != 0 && attr.Current > 0 && attr.Current <= a.thresholds.Thresholds[id] {
			h.Failing = []Failure{BelowThreshold}
		}
		if h.EnduranceUsed == nil && d.Kind == SSD {
			h.EnduranceUsed = wornBy(attr)
		}
		if unit := attrsWritten[attr.Name]; h.BytesWritten == nil && unit > 0 {
			h.BytesWritten = times(&attr.ValueRaw, unit)
		}
		if h.Celsius == nil && slices.Contains(attrsTemperature, attr.Name) {
			if now, _, _, _, err := attr.ParseAsTemperature(); err == nil {
				h.Celsius = celsius(now)
			}
		}
		if h.PowerOnHours == nil && attr.Name == "Power_On_Hours" {
			if on, err := attr.ParseAsDuration(); err == nil {
				hours := uint64(on.Hours())
				h.PowerOnHours = &hours
			}
		}
	}
	if h.BytesWritten != nil && *h.BytesWritten < d.written {
		h.BytesWritten = nil // 比开机以来写的还少：这个型号的单位不是名字说的那样，或者没有在数
	}
	return h, ""
}

func (a ataAnswers) statistic(offset int) *uint64 {
	if a.statistics == nil {
		return nil
	}
	value, ok := a.statistics.Get(offset)
	if !ok {
		return nil
	}
	return &value
}

// wornBy 说不出的为 nil。⛔ 不当成 0：有的牌子不给，有的归一化的值不在 1 到 100 里
func wornBy(attr smart.AtaSmartAttr) *float64 {
	switch {
	case slices.Contains(attrsLifeLeft, attr.Name) && attr.Current >= 1 && attr.Current <= 100:
		return percent(uint64(100 - attr.Current))
	case slices.Contains(attrsLifeUsed, attr.Name) && attr.ValueRaw <= 255:
		return percent(attr.ValueRaw)
	default:
		return nil
	}
}

// sectorCount 比盘的扇区还多的，是厂家在里面放了别的东西
func sectorCount(attrs map[uint8]smart.AtaSmartAttr, id uint8, most uint64) *uint64 {
	attr, ok := attrs[id]
	if !ok {
		return nil
	}
	count := attr.ValueRaw
	if attr.Type == smart.AtaDeviceAttributeTypeRaw16OptRaw16 {
		count &= low16
	}
	if count > most {
		return nil
	}
	return &count
}

func times(count *uint64, unit uint64) *uint64 {
	if count == nil || unit == 0 || *count == 0 || *count > 1<<63/unit {
		return nil
	}
	bytes := *count * unit
	return &bytes
}

func percent(used uint64) *float64 {
	ratio := float64(used) / 100
	return &ratio
}

// celsius 没有接传感器的给 0 或离谱的数
func celsius(now int) *float64 {
	if now <= 0 || now > 120 {
		return nil
	}
	value := float64(now)
	return &value
}

func sorted(attrs map[uint8]smart.AtaSmartAttr) []uint8 {
	ids := make([]uint8, 0, len(attrs))
	for id := range attrs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
