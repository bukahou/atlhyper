package aiops

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// MetricMemoryFilling 「内存快到上限」的指标名（detect/aiops/memoryfill 判，归到 SignalMemoryFilling）
const MetricMemoryFilling = "memory_filling"

// 「内存快到上限」怎么结束的
const (
	MemoryStoppedRising = "stopped"      // 不再涨了，或落下来了
	MemorySlower        = "slower"       // 还在涨，但慢了很多，一两天里到不了
	MemoryRestarted     = "restarted"    // 重启了、换了新的 Pod 或 Pod 没了：从头看起
	MemoryLimitRaised   = "limit_raised" // 上限调高了
	MemoryNoData        = "no_data"      // 一直没有内存的读数（metrics-server 停了等），看不出还在不在涨
	MemoryKilled        = "killed"       // 真的到了上限被系统终止（同一起里由「容器出问题」接着）
)

// MemoryFilling 一个工作负载的内存一直在涨、照这样一天之内会到上限的那几个数；几个 Pod 一起涨的取最先到的那个容器
type MemoryFilling struct {
	Pod       string `json:"pod"`
	Container string `json:"container"`
	// Pods 这个工作负载里一起在涨的有几个 Pod
	Pods int `json:"pods"`
	// LimitBytes 上限；NowBytes 现在用了多少；PerHourBytes 平均每小时涨多少
	LimitBytes   int64 `json:"limitBytes"`
	NowBytes     int64 `json:"nowBytes"`
	PerHourBytes int64 `json:"perHourBytes"`
	// Since 从什么时候起一直在涨（往回看不超过一天）
	Since time.Time `json:"since"`
	// FullFrom / FullTo 照现在的样子涨，大约在这两个时刻之间到上限（整点）
	FullFrom time.Time `json:"fullFrom"`
	FullTo   time.Time `json:"fullTo"`
	// Curve 这一次启动以来（最多一天）的内存
	Curve MemoryCurve `json:"curve"`
}

// MemoryCurve 等间隔的一串内存用量：每一格里最高的那个数，没有数的为 0
type MemoryCurve struct {
	From        time.Time `json:"from"`
	StepSeconds int       `json:"stepSeconds"`
	Bytes       []int64   `json:"bytes"`
}

// MemoryEnd 「内存快到上限」怎么结束的：恢复通知按它写
type MemoryEnd struct {
	Reason    string    `json:"reason"`
	Container string    `json:"container"`
	At        time.Time `json:"at"`
	// OldLimitBytes / LimitBytes 当时的上限、现在的上限（没调高的两者相同）
	OldLimitBytes int64 `json:"oldLimitBytes"`
	LimitBytes    int64 `json:"limitBytes"`
}

// JSON 落库的写法；nil 为空串
func (m *MemoryFilling) JSON() string {
	if m == nil {
		return ""
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ParseMemoryFilling 读回落库的；空串、读不了的为 nil
func ParseMemoryFilling(stored string) *MemoryFilling {
	if stored == "" {
		return nil
	}
	m := &MemoryFilling{}
	if json.Unmarshal([]byte(stored), m) != nil || m.LimitBytes == 0 {
		return nil
	}
	return m
}

// forModel 交给模型的写法：曲线一小时一个数（那一小时里最高的），最多二十几个
func (m *MemoryFilling) forModel() *MemoryFilling {
	if m == nil || m.Curve.StepSeconds <= 0 {
		return m
	}
	thin, each := *m, max(3600/m.Curve.StepSeconds, 1)
	thin.Curve = MemoryCurve{From: m.Curve.From, StepSeconds: m.Curve.StepSeconds * each}
	for hour := range slices.Chunk(m.Curve.Bytes, each) {
		thin.Curve.Bytes = append(thin.Curve.Bytes, slices.Max(hour))
	}
	return &thin
}

// In 里面的时刻换到一个时区
func (m MemoryFilling) In(zone *time.Location) MemoryFilling {
	m.Since, m.FullFrom, m.FullTo = m.Since.In(zone), m.FullFrom.In(zone), m.FullTo.In(zone)
	return m
}

// Words 给人看的一句：哪个容器、用了多少、涨得多快、大约什么时候到上限（时刻是哪个时区就按哪个写）
func (m MemoryFilling) Words() string { return m.WordsIn(wording.Of(wording.Default)) }

// WordsIn 同 Words，用一种语言写
func (m MemoryFilling) WordsIn(c *wording.Copy) string {
	t := &c.Memory
	pods := ""
	if m.Pods > 1 {
		pods = wording.Fill(t.Pods, "n", m.Pods)
	}
	return wording.Fill(t.Filling, "container", m.Container, "now", mebibytes(m.NowBytes), "limit", mebibytes(m.LimitBytes),
		"perHour", mebibytes(m.PerHourBytes), "since", m.Since.Format(wording.ShortTime), "full", fullWords(c, m.FullFrom, m.FullTo), "pods", pods)
}

// SoonIn 还有多久到上限：「内存大约 5 小时后到上限（现在 452Mi，上限 512Mi），先重启能顶一阵」；按到得早的那个时刻算
func (m MemoryFilling) SoonIn(c *wording.Copy, at time.Time) string {
	when := c.Now.MemoryAny
	if left := m.FullFrom.Sub(at); left > 90*time.Minute {
		when = wording.Fill(c.Now.MemoryHours, "n", int(math.Round(left.Hours())))
	}
	return wording.Fill(c.Now.MemorySoon, "time", when, "now", mebibytes(m.NowBytes), "limit", mebibytes(m.LimitBytes))
}

// fullWords 大约什么时候到上限：同一天的后一个时刻只写钟点，时区只写一次
func fullWords(c *wording.Copy, from, to time.Time) string {
	last := to.Format("15:04 MST")
	if from.YearDay() != to.YearDay() {
		last = to.Format(wording.ShortTime)
	}
	return wording.Fill(c.Memory.Between, "from", from.Format("01-02 15:04"), "to", last)
}

// WordsIn 恢复时说的一句：是哪一种
func (e MemoryEnd) WordsIn(c *wording.Copy) string {
	t := &c.Memory
	sentence := map[string]string{MemoryStoppedRising: t.Stopped, MemorySlower: t.Slower, MemoryLimitRaised: t.LimitRaised, MemoryNoData: t.NoData}[e.Reason]
	if sentence == "" {
		sentence = t.Restarted
	}
	return wording.Fill(sentence, "container", e.Container, "old", mebibytes(e.OldLimitBytes), "limit", mebibytes(e.LimitBytes))
}

// mebibytes 按 K8s 的写法：512Mi、1.27Gi；Gi 留两位小数，不到 10Mi 的留一位
func mebibytes(bytes int64) string {
	round := func(v, by float64) string { return strconv.FormatFloat(math.Round(v*by)/by, 'f', -1, 64) }
	switch mib := float64(bytes) / (1 << 20); {
	case mib >= 1024:
		return round(mib/1024, 100) + "Gi"
	case mib < 10:
		return round(mib, 10) + "Mi"
	default:
		return round(mib, 1) + "Mi"
	}
}
