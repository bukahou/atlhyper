package sustained

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

type countedHours struct{ reads int }

func (c *countedHours) ServicesHour(context.Context, string, time.Time) (*cluster.ServicesHour, error) {
	c.reads++
	return &cluster.ServicesHour{}, nil
}

// 一起开着超过七天：它之前的几个小时留着，不每一轮都从库里读；好了就丢掉
func TestHourStore_KeepsHoursBeforeLongEpisodes(t *testing.T) {
	reader := &countedHours{}
	s := newHourStore("c1", reader)
	now := time.Date(2026, 12, 25, 1, 30, 0, 0, time.UTC)
	begun := now.Add(-9 * 24 * time.Hour)
	for round := range 3 {
		before := reader.reads
		s.usualAt("shop/service/cart", now, begun)
		if read := reader.reads - before; round > 0 && read > 0 {
			t.Errorf("第 %d 轮又读了 %d 次", round+1, read)
		}
		s.forget(now, []time.Time{begun})
	}
	if s.forget(now, nil); len(s.tables) != 0 {
		t.Errorf("好了之后不用再留：还有 %d 个", len(s.tables))
	}
}
