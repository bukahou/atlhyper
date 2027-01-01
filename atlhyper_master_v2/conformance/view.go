package conformance

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// Convention 体检按的约定（OpenTelemetry 语义约定）
const Convention = "otel-semconv"

// UnrecognizedLimit 「收到了但不认识的名字」最多列几个（count 照给全数）
const UnrecognizedLimit = 100

// reportOf 快照里的体检结果与它的状态：没有 OTel / 旧版 Agent / 还没到 / 有结果
func reportOf(otel *cluster.OTelSnapshot) (*apm.ConformanceReport, string) {
	switch {
	case otel == nil:
		return nil, model.ConformanceStatusNoOTel
	case otel.Conformance == nil:
		return nil, model.ConformanceStatusUnsupported
	case !otel.Conformance.Full:
		return otel.Conformance, model.ConformanceStatusPending
	}
	return otel.Conformance, model.ConformanceStatusOK
}

// limits 页面说法里的几个数（取自后端的常量）
func limits() model.ConformanceLimits {
	return model.ConformanceLimits{IntervalMinutes: int(apm.ConformanceInterval / time.Minute), KeysLimit: apm.ConformanceKeysLimit,
		UnrecognizedLimit: UnrecognizedLimit}
}

func header(r *apm.ConformanceReport) (checkedAt string, window model.ConformanceWindow) {
	window.Minutes = int(apm.ConformanceWindow / time.Minute)
	if r == nil {
		return "", window
	}
	if r.WindowMinutes > 0 {
		window.Minutes = r.WindowMinutes
	}
	if !r.CheckedAt.IsZero() {
		checkedAt = r.CheckedAt.UTC().Format(time.RFC3339)
	}
	return checkedAt, window
}

// ServiceView 一个服务的体检（命名空间 + 服务名；env 为 nil 时这个服务只有一个环境就看它，有几个时先选）。
// canSeeNames = 调用者能看链路属性（traces.read）：没有时「收到了但不认识的名字」只给数、名字裁掉
func ServiceView(otel *cluster.OTelSnapshot, namespace, name string, env *string, canSeeNames bool, code CodeLookup) *model.ConformanceView {
	report, status := reportOf(otel)
	v := &model.ConformanceView{Status: status, Convention: Convention, Environments: []string{}, Items: []model.ConformanceItem{},
		Unrecognized: model.ConformanceUnrecognized{Hidden: !canSeeNames, Names: []model.ConformanceName{}}, Limits: limits()}
	v.CheckedAt, v.Window = header(report)
	if status != model.ConformanceStatusOK {
		return v
	}
	var matched []*apm.ServiceConformance
	for i := range report.Services {
		s := &report.Services[i]
		if s.Namespace == namespace && s.Name == name && (env == nil || s.Environment == *env) {
			matched = append(matched, s)
		}
	}
	switch {
	case len(matched) == 0:
		v.Status = model.ConformanceStatusNotSeen
		return v
	case len(matched) > 1:
		v.Status = model.ConformanceStatusEnvironmentRequired
		for _, s := range matched {
			v.Environments = append(v.Environments, s.Environment)
		}
		sort.Strings(v.Environments)
		return v
	}
	s := matched[0]
	if s.CheckedAt.After(report.CheckedAt) {
		v.CheckedAt = s.CheckedAt.UTC().Format(time.RFC3339) // 立刻重查过：这个服务按现查的时刻
	}
	res := JudgeWithCode(s, code.of(s))
	v.Service = &model.ConformanceServiceRef{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}
	v.Items, v.Summary, v.Truncated = res.Items, res.Summary, s.Truncated
	v.Unrecognized.Count = len(res.Unrecognized)
	if canSeeNames {
		v.Unrecognized.Names = res.Unrecognized
		if len(v.Unrecognized.Names) > UnrecognizedLimit {
			v.Unrecognized.Names, v.Unrecognized.Truncated = v.Unrecognized.Names[:UnrecognizedLimit], true
		}
	}
	return v
}

// ListView 全部服务的一览（env 不为 nil 时只列这个环境的）：缺的项多的在前，都报齐了的另放；各检查项缺了、只有旧名的服务数
func ListView(otel *cluster.OTelSnapshot, env *string, code CodeLookup) *model.ConformanceListView {
	report, status := reportOf(otel)
	v := &model.ConformanceListView{Status: status, Convention: Convention, Rows: []model.ConformanceRow{}, Complete: []model.ConformanceRow{},
		Keys: []model.ConformanceKeyCount{}, Limits: limits()}
	v.CheckedAt, v.Window = header(report)
	if status != model.ConformanceStatusOK {
		return v
	}
	counts := map[string]*model.ConformanceKeyCount{}
	var order []string
	for i := range report.Services {
		s := &report.Services[i]
		if env != nil && s.Environment != *env {
			continue
		}
		res := JudgeWithCode(s, code.of(s))
		row := model.ConformanceRow{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment, Summary: res.Summary,
			Missing: []string{}, Legacy: []string{}, Unrecognized: len(res.Unrecognized)}
		for _, it := range res.Items {
			if it.Grade != model.ConformanceGradeMissing && it.Grade != model.ConformanceGradeLegacy {
				continue
			}
			c := counts[it.Key]
			if c == nil {
				c = &model.ConformanceKeyCount{Key: it.Key}
				counts[it.Key] = c
				order = append(order, it.Key)
			}
			if it.Grade == model.ConformanceGradeMissing {
				row.Missing = append(row.Missing, it.Key)
				c.Missing++
			} else {
				row.Legacy = append(row.Legacy, it.Key)
				c.Legacy++
			}
		}
		v.Rows = append(v.Rows, row)
	}
	sort.SliceStable(v.Rows, func(i, j int) bool {
		a, b := v.Rows[i], v.Rows[j]
		if a.Summary.Missing != b.Summary.Missing {
			return a.Summary.Missing > b.Summary.Missing
		}
		if a.Summary.Legacy != b.Summary.Legacy {
			return a.Summary.Legacy > b.Summary.Legacy
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Environment < b.Environment
	})
	// 缺的、旧名的项都是 0 的排在最后，从那里切开
	gaps := sort.Search(len(v.Rows), func(i int) bool { return v.Rows[i].Summary.Missing == 0 && v.Rows[i].Summary.Legacy == 0 })
	v.Rows, v.Complete = v.Rows[:gaps], append(v.Complete, v.Rows[gaps:]...)
	// 检查项按判定表的顺序（第一次出现的先后即表里的先后）
	for _, k := range itemOrder(order) {
		v.Keys = append(v.Keys, *counts[k])
	}
	return v
}

// itemOrder 检查项按判定表里的顺序排
func itemOrder(keys []string) []string {
	rank := map[string]int{}
	for i, it := range Judge(&apm.ServiceConformance{}).Items {
		rank[it.Key] = i
	}
	sort.SliceStable(keys, func(i, j int) bool { return rank[keys[i]] < rank[keys[j]] })
	return keys
}
