package node

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
)

// tempRows 一个探头一行：十分钟的平均 81、现在 97，有采样的分钟数各不相同
type tempRows struct {
	sdk.Rows
	minutes []uint64
	at      int
}

func (r *tempRows) Next() bool   { r.at++; return r.at <= len(r.minutes) }
func (r *tempRows) Err() error   { return nil }
func (r *tempRows) Close() error { return nil }
func (r *tempRows) Scan(dest ...any) error {
	*dest[0].(*string), *dest[1].(*string), *dest[2].(*string) = "platform_board_0", "temp1", " CPU Temperature "
	*dest[3].(*float64), *dest[6].(*float64), *dest[7].(*uint64) = 97, 81.004, r.minutes[r.at-1]
	return nil
}

type tempClient struct {
	sdk.ClickHouseClient
	minutes []uint64
}

func (c tempClient) Query(context.Context, string, ...any) (sdk.Rows, error) {
	return &tempRows{minutes: c.minutes}, nil
}

// 十分钟里至少有五分钟有采样才给平均；不够的不给，⛔ 不拿现在的读数顶上
func TestFillTemperature_AverageNeedsFiveMinutes(t *testing.T) {
	minutes := []uint64{1, 4, 5, 10}
	nm := &metrics.NodeMetrics{}
	if err := (&metricsRepository{client: tempClient{minutes: minutes}}).fillTemperature(t.Context(), "node-1", nm, map[string]string{"platform_board_0": "board_sensors"}); err != nil {
		t.Fatal(err)
	}
	if len(nm.Temperature.Sensors) != len(minutes) {
		t.Fatalf("探头：%+v", nm.Temperature.Sensors)
	}
	for i, s := range nm.Temperature.Sensors {
		if s.CurrentC != 97 || s.Label != "CPU Temperature" || s.ChipName != "board_sensors" {
			t.Errorf("读数与名字：%+v", s)
		}
		if given := s.AvgC != nil; given != (minutes[i] >= 5) || given && *s.AvgC != 81 {
			t.Errorf("%d 分钟有采样：平均 %v", minutes[i], s.AvgC)
		}
	}
}
