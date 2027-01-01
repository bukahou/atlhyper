package insight

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// 看了不满 7 天：不说「最近 7 天没有事件」，说从什么时候开始看、到现在没有
func TestQuiet_WatchedLessThanAWeek(t *testing.T) {
	since := briefNow.Add(-26 * time.Hour).UTC().Format(time.RFC3339)
	ov := &model.IncidentsOverview{WatchedSince: &since}
	if got := incidentsInsight(ov); got.Headline.Code != phrases.CodeIncidentsQuietSince || got.Headline.Params["at"] != since || got.Tone != model.ToneOK {
		t.Errorf("事件页：%+v", got.Headline)
	}
}
