package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// flowTables 比对哪些表的整张内容。orderBy 非空的按它排（先后也是结果的一部分），其余按内容排
var flowTables = []struct{ name, orderBy string }{
	{name: "aiops_incidents"}, {name: "aiops_incident_entities"}, {name: "aiops_incident_timeline", orderBy: "incident_id, id"},
	{name: "aiops_incident_signals"}, {name: "aiops_incident_links"}, {name: "aiops_incident_impacts"}, {name: "aiops_incident_k8s_events"},
	{name: "aiops_incident_impact_checks"}, {name: "aiops_incident_recoveries"}, {name: "ai_reports"}, {name: "action_plans"}, {name: "action_plan_steps"},
	{name: "command_history"}, {name: "audit_logs"}, {name: "change_events"}, {name: "cluster_events"}, {name: "incident_postmortems"}, {name: "alerts"},
	{name: "notify_deliveries"}, {name: "notify_notices"}, {name: "node_boots"}, {name: "traced_service_workloads"}, {name: "known_service_envs"},
}

var (
	flowIncidentID = regexp.MustCompile(`inc-\d+`)
	flowUUID       = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|plan-[0-9a-f]{8,}|cmd-[0-9a-f-]{8,}`)
	// flowRandomID 通知批次、说明的随机编号，与自增编号：只当标识，不是结果
	flowRandomID = regexp.MustCompile(`\b[nb]-[0-9a-f]{16}\b`)
	flowRowID    = regexp.MustCompile(`"id":\d+`)
)

// flowComputed action_plans 里只有 MySQL 有的一列，由别的列算出来：代替 SQLite 只管一部分行的唯一索引
const flowComputed = "inflight"

// table 一张表的各行（每行一个 JSON）；自增编号只当先后用，不写出来
func (r *flowRig) table(name, orderBy string) []string {
	r.t.Helper()
	query := "SELECT * FROM " + name
	if orderBy != "" {
		query += " ORDER BY " + orderBy
	}
	rows, err := r.db.Conn.QueryContext(context.Background(), query)
	r.must(err)
	defer rows.Close()
	cols, err := rows.Columns()
	r.must(err)
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		r.must(rows.Scan(ptrs...))
		row := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok { // MySQL 的文字读出来是字节
				vals[i] = string(b)
			}
			if _, auto := vals[i].(int64); c == "id" && auto || vals[i] == nil || vals[i] == "" || c == flowComputed {
				continue
			}
			row[c] = vals[i]
		}
		r.oneCause(row)
		raw, err := json.Marshal(row)
		r.must(err)
		out = append(out, flowRandomID.ReplaceAllString(string(raw), "*"))
	}
	r.must(rows.Err())
	return out
}

// oneCause 调查报告里的原因按根本原因那一句比对：基准录的时候报告里只有一句，这里比的是快照怎么走成事件与方案，
// 两样原因怎么存由 investigation 的测试管
func (r *flowRig) oneCause(row map[string]any) {
	raw, _ := row["findings"].(string)
	if raw == "" {
		return
	}
	var f model.InvestigationFindings
	r.must(json.Unmarshal([]byte(raw), &f))
	if f.Causes == nil {
		return
	}
	f.RootCause = model.InvestigationRoot{Statement: f.Causes.Root.Statement, EntityKey: f.Causes.Root.EntityKey}
	f.Causes = nil
	one, err := json.Marshal(f)
	r.must(err)
	row["findings"], row["root_cause_analysis"] = string(one), f.RootCause.Statement
}

// names 事件号、方案与指令的编号 → 稳定的名字，与事件号 → 主体键：事件按集群、主体、开立先后编，其余按抹掉编号之后的内容排了再编
func (r *flowRig) names() (names, subjects *strings.Replacer) {
	rows, err := r.db.Conn.QueryContext(context.Background(), `SELECT id, cluster_id, subject FROM aiops_incidents ORDER BY cluster_id, subject, created_at, id`)
	r.must(err)
	defer rows.Close()
	var pairs, subjectOf []string
	nth := map[string]int{}
	for rows.Next() {
		var id, clusterID, subject string
		r.must(rows.Scan(&id, &clusterID, &subject))
		key := clusterID + ":" + subject
		nth[key]++
		pairs = append(pairs, id, fmt.Sprintf("<%s#%d>", key, nth[key]))
		subjectOf = append(subjectOf, id, subject)
	}
	r.must(rows.Err())
	incidents := strings.NewReplacer(pairs...)
	for _, table := range []string{"action_plans", "command_history", "change_events"} {
		type keyed struct{ content, id string }
		var list []keyed
		ids, err := r.db.Conn.QueryContext(context.Background(), "SELECT * FROM "+table)
		r.must(err)
		ids.Close()
		for _, row := range r.table(table, "") {
			var v map[string]any
			r.must(json.Unmarshal([]byte(row), &v))
			id, _ := v["id"].(string)
			if id == "" {
				id, _ = v["command_id"].(string)
			}
			list = append(list, keyed{flowUUID.ReplaceAllString(incidents.Replace(row), "*"), id})
		}
		slices.SortFunc(list, func(a, b keyed) int { return strings.Compare(a.content, b.content) })
		for i, k := range list {
			pairs = append(pairs, k.id, fmt.Sprintf("<%s#%d>", table, i+1))
		}
	}
	return strings.NewReplacer(pairs...), strings.NewReplacer(subjectOf...)
}

// dump 整份结果：引擎发出的变化与通知（按时刻）、各表的内容、每起事件的详情页
func (r *flowRig) dump() string {
	r.t.Helper()
	names, subjects := r.names()
	var b strings.Builder
	section := func(title string, lines []string) {
		fmt.Fprintf(&b, "== %s（%d）\n", title, len(lines))
		for _, l := range lines {
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	r.mu.Lock()
	noted := slices.Clone(r.lines)
	r.mu.Unlock()
	for i := range noted {
		noted[i].subject = subjects.Replace(noted[i].subject)
	}
	slices.SortStableFunc(noted, func(a, b flowLine) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		return strings.Compare(a.cluster+"\x00"+a.subject, b.cluster+"\x00"+b.subject)
	})
	lines := make([]string, len(noted))
	for i, l := range noted {
		raw, err := json.Marshal(l.detail)
		r.must(err)
		lines[i] = names.Replace(fmt.Sprintf("%s %s %s %s %s", l.at.UTC().Format("01-02 15:04:05"), l.cluster, l.subject, l.what, raw))
	}
	section("变化与通知", lines)
	for _, t := range flowTables {
		rows := r.table(t.name, t.orderBy)
		for i := range rows {
			rows[i] = names.Replace(rows[i])
		}
		if t.orderBy == "" {
			slices.Sort(rows)
		} else { // 各起事件的先后按名字，起内按写入先后
			key := func(s string) string { return s[strings.Index(s, `"incident_id"`):] }
			slices.SortStableFunc(rows, func(a, b string) int {
				ka, kb := key(a), key(b)
				return strings.Compare(ka[:strings.Index(ka, ">")], kb[:strings.Index(kb, ">")])
			})
		}
		section(t.name, rows)
	}
	section("事件详情", r.details(names))
	out := flowRowID.ReplaceAllString(b.String(), `"id":0`)
	left := flowIncidentID.FindString(out)
	if left != "" {
		r.t.Errorf("还有没换成名字的事件号：%s", left)
	}
	return out
}

// details 每起事件的详情页（按名字排）
func (r *flowRig) details(names *strings.Replacer) []string {
	ctx := context.Background()
	list, _, err := r.engine.GetIncidents(ctx, aiops.IncidentQueryOpts{Limit: 1000})
	r.must(err)
	var out []string
	for _, inc := range list {
		d, err := r.engine.GetIncidentDetail(ctx, inc.ID)
		r.must(err)
		// 同一轮里开立、归并的几起时刻相同，列出来的先后不定
		sortRefs(inc.Impacted, inc.CoGroup)
		sortRefs(d.Impacted, d.CoGroup)
		raw, err := json.Marshal(struct {
			Listed *aiops.Incident
			Detail *aiops.IncidentDetail
			Hold   aiops.CoGroupHold
			Root   string
			Queue  any
		}{inc, d, r.engine.CoGroupHold(inc.ID), r.engine.LinkedRoot(inc.ID), analysisStatus(r, inc.ID)})
		r.must(err)
		out = append(out, names.Replace(string(raw)))
	}
	slices.Sort(out)
	return out
}

func sortRefs(impacted []aiops.IncidentLinkRef, group *aiops.IncidentCoGroup) {
	bySubject := func(a, b aiops.IncidentLinkRef) int { return strings.Compare(a.Subject, b.Subject) }
	slices.SortStableFunc(impacted, bySubject)
	if group != nil {
		slices.SortStableFunc(group.Members, bySubject)
	}
}

func analysisStatus(r *flowRig, id string) any {
	job, _ := r.enricher.AnalysisStatus(id)
	return job
}

// page 中途打开事件列表：正在等保持期、依据断了、排在第几个这些只在内存里的状态
func (r *flowRig) page(title string) {
	list, _, err := r.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{Limit: 1000})
	r.must(err)
	type row struct {
		ID, Cluster, Subject, State string
		Clearing                    *aiops.IncidentClearing
		Gaps                        []aiops.EvidenceGap
		Queue                       any
		Hold                        aiops.CoGroupHold
	}
	rows := make([]row, len(list))
	for i, inc := range list {
		rows[i] = row{inc.ID, inc.ClusterID, inc.Subject, string(inc.State), inc.Clearing, inc.EvidenceGaps, analysisStatus(r, inc.ID), r.engine.CoGroupHold(inc.ID)}
	}
	slices.SortFunc(rows, func(a, b row) int {
		return strings.Compare(a.Cluster+a.Subject+a.ID, b.Cluster+b.Subject+b.ID)
	})
	r.note("", "", "列表 "+title, rows)
}
