// Package macreading 一台真的 Mac 上的 Agent 报过的一次指标，与 Station 拿它填出来的样子。只给测试用：
// Station 的查询（假的库与真的 ClickHouse 各一遍）、主控的页面都用这一份，中间哪一段改了名字、单位都会对不上。
package macreading

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"AtlHyper/model_v3/metrics"
)

// Name 这台机器登记的名字
const Name = "mini"

//go:embed reading.txt
var reading string

//go:embed station.json
var station []byte

// Sample 一条序列
type Sample struct {
	Name       string
	Labels     map[string]string
	Value      float64
	Cumulative bool
	PerSecond  float64 // 累计的之后每秒涨多少
}

var (
	sampleLine = regexp.MustCompile(`^(\w+)(?:\{(.*)\})? (\S+)(?: \+(\S+))?$`)
	labelPair  = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

// Samples 报的各条
func Samples() ([]Sample, error) {
	var out []Sample
	for line := range strings.Lines(reading) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		parts := sampleLine.FindStringSubmatch(line)
		if parts == nil {
			return nil, fmt.Errorf("读不懂的一行 %q", line)
		}
		s := Sample{Name: parts[1], Labels: map[string]string{}, Cumulative: parts[4] != ""}
		for _, pair := range labelPair.FindAllStringSubmatch(parts[2], -1) {
			s.Labels[pair[1]] = pair[2]
		}
		var err error
		if s.Value, err = strconv.ParseFloat(parts[3], 64); err != nil {
			return nil, fmt.Errorf("%q：%w", line, err)
		}
		if s.Cumulative {
			if s.PerSecond, err = strconv.ParseFloat(parts[4], 64); err != nil {
				return nil, fmt.Errorf("%q：%w", line, err)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// FromStation Station 拿它填出来、送给主控的那一份。什么时刻读的、开机多久跟着现在变，不在里面
func FromStation() (metrics.NodeMetrics, error) {
	var out metrics.NodeMetrics
	err := json.Unmarshal(station, &out)
	return out, err
}

// CheckStation 填出来的与存着的那一份是不是一样；不一样时带上填出来的，好对照着改
func CheckStation(got metrics.NodeMetrics) error {
	samples, err := Samples()
	if err != nil {
		return err
	}
	for _, s := range samples {
		if s.Name != "node_boot_time_seconds" {
			continue
		}
		if up := time.Now().Unix() - int64(s.Value); got.Uptime < up-60 || got.Uptime > up {
			return fmt.Errorf("开机 %d 秒，该是 %d", got.Uptime, up)
		}
	}
	got.Uptime, got.Timestamp = 0, time.Time{}
	text, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		return err
	}
	if string(text) != strings.TrimSpace(string(station)) {
		return fmt.Errorf("与 station.json 不一样：\n%s", text)
	}
	return nil
}
