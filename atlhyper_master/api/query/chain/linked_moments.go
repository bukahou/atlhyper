package chain

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 源头与受影响的那几起另外要读的：各自什么时候开始变坏、坏过几次时的各段

// SignalsReader 读一起事件的成员信号（查询层传事件引擎的读法）
type SignalsReader func(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error)

// WithLinkedOnsets 给源头与受影响的那几起补上 Onset（它们各自根因实体的信号开始变坏的时刻），
// 故障链上这几行与本事件各环比的就是同一种时刻。返回补过的副本，不改传入的 detail；读不到的那一起留零值
func WithLinkedOnsets(ctx context.Context, detail *aiops.IncidentDetail, read SignalsReader) *aiops.IncidentDetail {
	if read == nil || (detail.Root == nil && len(detail.Impacted) == 0) {
		return detail
	}
	cp := *detail
	onsetOf := func(ref aiops.IncidentLinkRef) time.Time {
		signals, err := read(ctx, ref.IncidentID)
		if err != nil {
			return time.Time{}
		}
		at, _ := rootOnset(signals, ref.RootCause)
		return at
	}
	if detail.Root != nil {
		root := *detail.Root
		root.Onset = onsetOf(root)
		cp.Root = &root
	}
	cp.Impacted = make([]aiops.IncidentLinkRef, len(detail.Impacted))
	for i, ref := range detail.Impacted {
		ref.Onset = onsetOf(ref)
		cp.Impacted[i] = ref
	}
	return &cp
}

// SegmentsReader 读一起事件真的坏着的各段（查询层传事件引擎的读法）
type SegmentsReader func(ctx context.Context, incidentID string) ([]aiops.IncidentSegment, error)

// WithLinkedSegments 给源头与受影响的那几起里坏过不止一次的补上各段，「怎么传开的」不把中间好着的时间也画成坏的。
// 返回补过的副本，不改传入的 detail；读不到的那一起留空，照旧画成一整段
func WithLinkedSegments(ctx context.Context, detail *aiops.IncidentDetail, read SegmentsReader) *aiops.IncidentDetail {
	cp := *detail
	filled := func(ref aiops.IncidentLinkRef) aiops.IncidentLinkRef {
		if ref.Recurrence > 0 {
			if segments, err := read(ctx, ref.IncidentID); err == nil {
				ref.Segments = segments
			}
		}
		return ref
	}
	if detail.Root != nil {
		root := filled(*detail.Root)
		cp.Root = &root
	}
	cp.Impacted = make([]aiops.IncidentLinkRef, len(detail.Impacted))
	for i, ref := range detail.Impacted {
		cp.Impacted[i] = filled(ref)
	}
	return &cp
}
