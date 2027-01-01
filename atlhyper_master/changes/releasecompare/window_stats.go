package releasecompare

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

type span struct{ from, to time.Time }

type apmRow = apm.APMService

// errNoMoreQueries 这一轮查够了，下一轮接着
var errNoMoreQueries = errors.New("这一轮查够了")

// windowStats 一轮里按时间窗查服务统计：一次查出这一段里所有服务，同一段只查一次；一条一条来
type windowStats struct {
	apm         apmwindow.Querier
	clusterID   string
	left, asked int
	got         map[span][]apmRow
	// usual 前几天这个时候、各接口平时的样子（主控自己存着的）；没接上为 nil
	usual *sustained.UsualHours
}

// othersPerMinute 这一段里别的服务合起来每分钟几个请求；这一段还没查过时 ok 为假
func (s *windowStats) othersPerMinute(w span, id serviceresolve.TracedIdentity) (v float64, ok bool) {
	rows, ok := s.got[w]
	if !ok || !w.to.After(w.from) {
		return 0, false
	}
	for _, r := range rows {
		if r.Name != id.Name || r.Namespace != id.Namespace {
			v += float64(r.SpanCount)
		}
	}
	return v / w.to.Sub(w.from).Minutes(), true
}

func (s *windowStats) of(ctx context.Context, w span, id serviceresolve.TracedIdentity) (*model.ReleaseWindow, error) {
	out := &model.ReleaseWindow{From: w.from.Format(time.RFC3339), To: w.to.Format(time.RFC3339)}
	if !w.to.After(w.from) {
		return out, nil
	}
	rows, ok := s.got[w]
	if !ok {
		if s.left <= 0 {
			return nil, errNoMoreQueries
		}
		s.left, s.asked = s.left-1, s.asked+1
		var err error
		if rows, err = apmwindow.Services(ctx, s.apm, s.clusterID, command.TimeWindow{StartTime: out.From, EndTime: out.To}, 0); err != nil {
			return nil, err
		}
		s.got[w] = rows
	}
	fillWindow(out, rows, id)
	return out, nil
}
