package nodemetrics

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	dto "github.com/prometheus/client_model/go"
)

const labelChip = "chip"

// originalChips 温度芯片的名字改回 1.8.2 的写法：新的名字 → 原来的名字，没有改过名字的不在里面。
//
// 芯片按所在的设备起名。几个 hwmon 目录在同一个设备下面时（主板的风扇与温度常是这样），1.12 起在名字后面加上 name 文件的内容或
// 目录名来分开；1.8.2 它们用同一个名字。查询与以前存下的都认原来的名字。
//
// 名字怎么来照着 node_exporter v1.13.1 的 collector/hwmon_linux.go（hwmonName 与 Update）。
func originalChips(sysPath string) map[string]string {
	type chip struct{ dir, base, name string }
	var chips []chip
	sharing, sameName := map[string]int{}, map[string]int{}
	dirs, _ := filepath.Glob(filepath.Join(sysPath, "class", "hwmon", "*")) // 没有这个目录 = 这台机器没有温度芯片
	slices.Sort(dirs)
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "name")) // 可以没有
		c := chip{dir: dir, base: chipBaseName(dir, string(raw)), name: strings.TrimSpace(string(raw))}
		if c.base == "" {
			continue
		}
		chips = append(chips, c)
		sharing[c.base]++
		sameName[c.base+"\x00"+c.name]++
	}
	renamed := map[string]string{}
	for _, c := range chips {
		if sharing[c.base] < 2 {
			continue
		}
		suffix := cleanChipName(c.name)
		if suffix == "" || sameName[c.base+"\x00"+c.name] > 1 {
			suffix = cleanChipName(filepath.Base(c.dir))
		}
		renamed[c.base+"_"+suffix] = c.base
	}
	return renamed
}

// chipBaseName 芯片按设备起的名字：设备所在的总线加设备名；没有设备时依次用 name 文件、目录名
func chipBaseName(dir, name string) string {
	if device, err := filepath.EvalSymlinks(filepath.Join(dir, "device")); err == nil {
		parent, deviceName := filepath.Split(device)
		bus, deviceName := cleanChipName(filepath.Base(parent)), cleanChipName(deviceName)
		if bus != "" && deviceName != "" {
			return bus + "_" + deviceName
		}
		if deviceName != "" {
			return deviceName
		}
	}
	if cleaned := cleanChipName(name); cleaned != "" {
		return cleaned
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	return cleanChipName(filepath.Base(real))
}

var notInChipName = regexp.MustCompile(`[^a-z0-9:_]`)

func cleanChipName(name string) string {
	return strings.Trim(notInChipName.ReplaceAllLiteralString(strings.ToLower(name), "_"), "_")
}

// restoreChipNames 把改过的名字换回来。换回来之后几个芯片重名，同一个传感器会有两条：留下第一条，1.8.2 也只给得出一条
func restoreChipNames(family *dto.MetricFamily, original map[string]string) {
	if len(original) == 0 || !strings.HasPrefix(family.GetName(), "node_hwmon_") {
		return
	}
	seen := map[string]bool{}
	family.Metric = slices.DeleteFunc(family.Metric, func(m *dto.Metric) bool {
		var key strings.Builder
		for _, label := range m.Label {
			value := label.GetValue()
			if base, ok := original[value]; ok && label.GetName() == labelChip {
				value = base
				label.Value = &value
			}
			key.WriteString(label.GetName() + "\x00" + value + "\x00")
		}
		duplicate := seen[key.String()]
		seen[key.String()] = true
		return duplicate
	})
}
