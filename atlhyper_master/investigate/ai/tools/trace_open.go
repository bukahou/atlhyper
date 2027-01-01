package tools

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/services/tracesteps"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

const (
	// maxTraceSegments 打开一条链路最多列几行（连着重复的算一行）
	maxTraceSegments = 30
	// maxTracePlaces 时间花在哪最多列几处
	maxTracePlaces = 8
	// maxTraceRuns 最多写几个服务跑在哪个 Pod
	maxTraceRuns = 10
	// maxTraceErrorRunes 出错信息截到多少个字符（与日志正文同一个数）
	maxTraceErrorRunes = command.AILogTextRunes
)

// openTraceDescription 工具说明里打开一条链路的那几句
const openTraceDescription = "\n给 trace_id 打开一条链路，看这一次请求慢在哪：timeSpent 是时间花在哪几处（where=process 是服务自己的进程里、不在任何下游；" +
	"database 是等数据库；downstream 是等被调方、对方没有记录；between 是调用方等到的比被调方自己记的多出来的，多半是网络、连接或排队），" +
	"slowest 是自己花得最多的那一段（没有特别突出的就不给）；segments 是每一段：谁、做什么、从第几毫秒开始（startMs）、花了多久（durationMs）、其中自己花的（ownMs）、报没报错，" +
	"连着重复的合成一行写次数（times），最多 %d 行，先给最费时的一条路，其余在 omitted 里给个数与时长。" +
	"平均与 P95 盖得住偶尔很慢的一次：说「不在下游」之前，先打开一条最慢的看。数据库语句的原文不给。"

// traceSegment 一条链路里的一段（或连着重复的几段）
type traceSegment struct {
	Depth     int    `json:"depth"`
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Kind      string `json:"kind"`
	Peer      string `json:"peer,omitempty"`
	// Database 数据库的段：种类、库、操作、表（语句不给，StatementWithheld 说明有）
	Database *traceDatabase `json:"database,omitempty"`
	StartMs  float64        `json:"startMs"`
	// DurationMs 花了多久；重复的几段合成一行时是从第一段开始到最后一段结束
	DurationMs float64 `json:"durationMs"`
	OwnMs      float64 `json:"ownMs"`
	Times      int     `json:"times,omitempty"`
	EachAtMost float64 `json:"slowestOnceMs,omitempty"`
	HTTPStatus int     `json:"httpStatus,omitempty"`
	Error      string  `json:"error,omitempty"`
	Slowest    bool    `json:"slowest,omitempty"`
}

type traceDatabase struct {
	System            string `json:"system"`
	Name              string `json:"name,omitempty"`
	Operation         string `json:"operation,omitempty"`
	Table             string `json:"table,omitempty"`
	StatementWithheld bool   `json:"statementWithheld,omitempty"`
}

// traceRun 这条链路里一个服务跑在哪个 Pod、什么版本（再查这个 Pod 的资源与日志用）
type traceRun struct {
	Service string `json:"service"`
	Pod     string `json:"pod,omitempty"`
	Node    string `json:"node,omitempty"`
	Version string `json:"version,omitempty"`
}

type traceOmitted struct {
	Segments int     `json:"segments"`
	OwnMs    float64 `json:"ownMs"`
}

type openedTrace struct {
	TraceID    string                  `json:"traceId"`
	StartedAt  string                  `json:"startedAt"`
	DurationMs float64                 `json:"durationMs"`
	Spans      int                     `json:"spans"`
	HasError   bool                    `json:"hasError"`
	TimeSpent  []tracesteps.TraceSpent `json:"timeSpent"`
	// PlacesOmitted 时间花在哪没列出来的几处（按时间从多到少，列的都比它们多）
	PlacesOmitted int            `json:"placesOmitted,omitempty"`
	Slowest       *traceSegment  `json:"slowest,omitempty"`
	Segments      []traceSegment `json:"segments"`
	Omitted       *traceOmitted  `json:"omitted,omitempty"`
	RunsOn        []traceRun     `json:"runsOn"`
}

// openTrace 打开一条链路（链路详情页同一条指令、同一套算法），写成模型读得懂的每一段
func openTrace(ctx context.Context, d Deps, clusterID, traceID string) (string, error) {
	if d.Commands == nil {
		return "", errNotWired("链路查询")
	}
	detail, err := traceDetail(ctx, d, clusterID, traceID)
	if err != nil {
		return "", err
	}
	detail, dropped := toolkit.HideTestToolsIn(detail, hiddenOf(ctx))
	if !dropped.IsZero() {
		if inv, ok := toolkit.InvocationFrom(ctx); ok {
			inv.RecordNarrowed(dropped)
		}
	}
	if len(detail.Spans) == 0 {
		return "", fmt.Errorf("%w：没有找到链路 %s", toolkit.ErrNotFound, traceID)
	}
	return marshal(traceForModel(detail))
}

func traceForModel(detail *apm.TraceDetail) openedTrace {
	spans := detail.Spans
	started := spans[0].Timestamp
	for _, s := range spans {
		if s.Timestamp.Before(started) {
			started = s.Timestamp
		}
	}
	places := tracesteps.TraceSpentAt(spans)
	out := openedTrace{TraceID: detail.TraceId, StartedAt: started.UTC().Format(time.RFC3339Nano), DurationMs: detail.DurationMs, Spans: len(spans),
		HasError: detail.FirstErrorSpan() != nil, TimeSpent: places[:min(len(places), maxTracePlaces)], PlacesOmitted: max(0, len(places)-maxTracePlaces), RunsOn: traceRunsOn(spans)}

	rows := traceRows(spans, tracesteps.SlowestOwnSpan(spans, detail.DurationMs))
	kept := rowsToKeep(rows, tracesteps.SlowPathOf(spans).SpanIDs)
	for i, r := range rows {
		if r.seg.Slowest {
			seg := r.seg
			out.Slowest = &seg
		}
		if kept[i] {
			out.Segments = append(out.Segments, r.seg)
			continue
		}
		if out.Omitted == nil {
			out.Omitted = &traceOmitted{}
		}
		out.Omitted.Segments += len(r.ids)
		out.Omitted.OwnMs = roundMs(out.Omitted.OwnMs + r.seg.OwnMs)
	}
	return out
}

// traceRow 一行与它合了哪几段
type traceRow struct {
	seg traceSegment
	ids []string
}

// traceRows 每一段一行，连着重复的合成一行（与瀑布图同一个规则）
func traceRows(spans []apm.Span, slowest string) []traceRow {
	own := tracesteps.OwnDurations(spans)
	runs := map[string]tracesteps.SpanRun{}
	for _, r := range tracesteps.RepeatedRuns(spans) {
		runs[r.FirstSpanID] = r
	}
	var rows []traceRow
	for i := 0; i < len(spans); {
		row, n := traceRow{seg: segmentOf(spans[i])}, 1
		if run, ok := runs[spans[i].SpanId]; ok {
			n = run.Count
			row.seg.Times, row.seg.DurationMs, row.seg.EachAtMost = n, run.ElapsedMs, roundMs(run.SlowestMs)
		}
		for j := i; j < i+n; j++ {
			row.ids = append(row.ids, spans[j].SpanId)
			row.seg.OwnMs += own[j]
			row.seg.Slowest = row.seg.Slowest || spans[j].SpanId == slowest
		}
		row.seg.OwnMs = roundMs(row.seg.OwnMs)
		rows = append(rows, row)
		i += n
	}
	return rows
}

// rowsToKeep 行数超过上限时留哪几行：最费时的一条路、出错的，其余按自己花的时间从多到少补满
func rowsToKeep(rows []traceRow, slowPath []string) []bool {
	kept := make([]bool, len(rows))
	order := make([]int, len(rows))
	for i := range rows {
		order[i] = i
	}
	rank := func(i int) int {
		switch r := rows[i]; {
		case slices.ContainsFunc(r.ids, func(id string) bool { return slices.Contains(slowPath, id) }):
			return 0
		case r.seg.Error != "":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if c := cmp.Compare(rank(a), rank(b)); c != 0 {
			return c
		}
		return cmp.Compare(rows[b].seg.OwnMs, rows[a].seg.OwnMs)
	})
	for _, i := range order[:min(len(order), maxTraceSegments)] {
		kept[i] = true
	}
	return kept
}

func segmentOf(s apm.Span) traceSegment {
	seg := traceSegment{Depth: s.Depth, Service: tracedServiceName(s), Operation: s.Operation, Kind: s.SpanKind, StartMs: s.OffsetMs, DurationMs: roundMs(s.DurationMs)}
	if seg.Operation == "" {
		seg.Operation = s.SpanName
	}
	if s.Peer != nil {
		if seg.Peer = s.Peer.Service; seg.Peer == "" {
			seg.Peer = s.Peer.Address
		}
	}
	if s.HTTP != nil {
		seg.HTTPStatus = s.HTTP.StatusCode
	}
	if db := s.DB; db != nil {
		seg.Database = &traceDatabase{System: db.System, Name: db.Name, Operation: db.Operation, Table: db.Table, StatementWithheld: db.Statement != ""}
	}
	if s.IsError() {
		seg.Error = traceErrorText(s)
	}
	return seg
}

// traceErrorText 出错的段写什么：错误类型与信息，都没有时写状态说明；还是没有时照实写只标了出错
func traceErrorText(s apm.Span) string {
	text := s.StatusMessage
	if s.Error != nil && (s.Error.Type != "" || s.Error.Message != "") {
		text = s.Error.Message
		if s.Error.Type != "" {
			text = s.Error.Type + ": " + s.Error.Message
		}
	}
	if text == "" {
		return "只标了出错，没有记下错误信息"
	}
	return truncate.Runes(text, maxTraceErrorRunes, "…")
}

func tracedServiceName(s apm.Span) string {
	if ns := s.Resource.NamespaceName; ns != "" {
		return ns + "/" + s.ServiceName
	}
	return s.ServiceName
}

func traceRunsOn(spans []apm.Span) []traceRun {
	out := []traceRun{}
	for _, s := range spans {
		r := traceRun{Service: tracedServiceName(s), Pod: s.Resource.PodName, Node: s.Resource.NodeName, Version: s.Resource.ServiceVersion}
		if r.Pod == "" && r.Version == "" || slices.Contains(out, r) {
			continue
		}
		if out = append(out, r); len(out) == maxTraceRuns {
			break
		}
	}
	return out
}

func roundMs(v float64) float64 { return math.Round(v*100) / 100 }
