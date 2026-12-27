package releasecompare

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/sustained"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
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
