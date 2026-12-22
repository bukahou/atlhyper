// query_cluster 的 describe 对 Deployment / StatefulSet / DaemonSet：原来的对象之外，另给它下面各 Pod 的现状、近 24 小时的重启、
// 上次终止的原因 / 退出码 / 时刻、探针配置、合并后的 Warning 事件、上次终止前后的日志尾巴 —— 一次调用就能回答「它为什么老重启」。
// 只加字段：对象原来的字段一个不动（MCP 是对外契约）。日志与事件各按自己的权限；日志照「容器日志」的留存规则，只给同步等待方、不落库
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

const (
	// maxDescribedPods 最多列几个 Pod 的明细：不超过它时全列；超过时先列有问题的，其余只给个数
	maxDescribedPods = 5
	// maxWorkloadLogPods 最多读几个容器的日志（近 24 小时里最近终止过的在前），每个读上一次运行与现在运行的末尾
	maxWorkloadLogPods      = 2
	workloadLogPreviousTail = 30
	workloadLogCurrentTail  = 10
	maxLogTailRunes         = 1500
	maxWorkloadEvents       = 8
	workloadRecentWindow    = 24 * time.Hour
	// logsNotStoredText 库里存的那一份里代替日志正文的话
	logsNotStoredText = "（容器日志不保存：AI 当时读到了，这里只留占位）"
)

// workloadDescribeKinds describe 另给 Pod 摘要的几类
var workloadDescribeKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// podLogsAccess / eventsAccess 日志与事件那两部分各自的权限与档：与单独调 get_logs、get_events 时相同
var (
	podLogsAccess = toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S1Content}
	eventsAccess  = toolkit.Access{Permission: toolkit.PermEventsRead, Sensitivity: toolkit.S0Shape}
)

// workloadBrief describe 加在对象前面的几项
type workloadBrief struct {
	// ResolvedBy 问的名字不是这个工作负载自己的名字时：按什么认到的
	ResolvedBy string `json:"resolvedBy,omitempty"`
	// PodsStatus ok / stale（Pod 这一轮没采到，是上一轮的）/ unavailable（读不到快照：Pod 看不到，不是没有）
	PodsStatus          string        `json:"podsStatus"`
	Pods                *workloadPods `json:"pods"`
	WarningEvents       *mergedEvents `json:"warningEvents"`
	WarningEventsHidden bool          `json:"warningEventsHidden,omitempty"`
	LogTails            []logTail     `json:"logTails"`
	LogTailsHidden      bool          `json:"logTailsHidden,omitempty"`
}

type workloadPods struct {
	AsOf         time.Time `json:"asOf"` // 快照的时刻
	Total        int       `json:"total"`
	WithProblems int       `json:"withProblems"` // 没就绪、近 24 小时重启过、正在被删除或容器停在某个原因上
	Items        []podLine `json:"items"`
	// NotListed 没列明细的个数；NotListedWithProblems 其中有问题的
	NotListed             int               `json:"notListed"`
	NotListedWithProblems int               `json:"notListedWithProblems,omitempty"`
	Probes                []containerProbes `json:"probes"`
	Note                  string            `json:"note,omitempty"`
}

type podLine struct {
	Name          string          `json:"name"`
	Node          string          `json:"node"`
	Phase         string          `json:"phase"`
	Reason        string          `json:"reason,omitempty"`
	Ready         string          `json:"ready"`
	CreatedAt     time.Time       `json:"createdAt"`
	Deleting      bool            `json:"deleting,omitempty"`
	RestartsTotal int32           `json:"restartsTotal"` // 这个实例建出来之后累计
	Restarts24h   recentRestarts  `json:"restarts24h"`
	Containers    []containerLine `json:"containers"`
}

// recentRestarts 近 24 小时重启几次。K8s 只留累计次数与最后一次终止的时刻：说得清时给 count，
// 说不清时 count 为 null、note 写为什么，知道最近一次在 24 小时内时另给 atLeast
type recentRestarts struct {
	Count   *int   `json:"count"`
	AtLeast *int   `json:"atLeast,omitempty"`
	Note    string `json:"note,omitempty"`
}

type containerLine struct {
	Name            string            `json:"name"`
	State           string            `json:"state"`
	StateReason     string            `json:"stateReason,omitempty"`
	Ready           bool              `json:"ready"`
	Restarts        int32             `json:"restarts"`
	LastTermination *terminationLine  `json:"lastTermination"` // null = 没有上一次终止的记录
	Requests        map[string]string `json:"requests,omitempty"`
	Limits          map[string]string `json:"limits,omitempty"`
}

type terminationLine struct {
	Reason   string `json:"reason"`
	ExitCode *int32 `json:"exitCode"` // null = 不知道（Agent 没带）
	At       string `json:"at,omitempty"`
}

type containerProbes struct {
	Container string `json:"container"`
	Liveness  string `json:"liveness"`
	Readiness string `json:"readiness"`
	Startup   string `json:"startup"`
}

type mergedEvents struct {
	SinceHours int               `json:"sinceHours"`
	Items      []mergedEventLine `json:"items"`
	NotListed  int               `json:"notListed,omitempty"`
	Status     string            `json:"status"` // ok / unavailable（没读到，不是没有）
}

// mergedEventLine 工作负载自己、它的 ReplicaSet 与各 Pod（含已删掉的）的同一原因、同一类消息合成一条
type mergedEventLine struct {
	Reason    string    `json:"reason"`
	Message   string    `json:"message"` // 最近一次的原文
	Objects   int       `json:"objects"` // 出在几个对象上
	Object    string    `json:"object"`  // 最近一次出在哪个对象上
	Count     int32     `json:"count"`   // 自首次以来的累计次数（各对象相加）
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

type logTail struct {
	Pod          string `json:"pod"`
	Container    string `json:"container"`
	TerminatedAt string `json:"terminatedAt,omitempty"`
	PreviousRun  string `json:"previousRun"` // 上次终止之前那一次运行的末尾
	CurrentRun   string `json:"currentRun"`  // 终止之后现在这一次运行的末尾
}

// describeWorkload 读对象（经 Agent）+ 快照里的 Pod + 持久化的 Warning 事件 + 近 24 小时终止过的容器的日志
func describeWorkload(ctx context.Context, d Deps, clusterID string, p queryClusterParams, hidden testtools.List, readObject func(queryClusterParams) (string, error)) (string, error) {
	snap := snapshotOf(d.Snapshots, clusterID)
	brief := workloadBrief{PodsStatus: "unavailable", LogTails: []logTail{}}
	if snap != nil && p.Namespace != "" && !hidden.HasNamespace(p.Namespace) && !snap.HasWorkload(p.Namespace, p.Kind, p.Name) {
		// 问的名字不是这个工作负载：只认到一个这几类的就查它，写明按什么认的；认不到的照原名查，查不到时另有提示
		if l := lookupWorkload(snap, p.Namespace, p.Name, false, hidden); len(l.Found) == 1 && slices.Contains(workloadDescribeKinds, l.Found[0].Kind) {
			brief.ResolvedBy = nameHint(snap, p.Kind, p.Namespace, p.Name, hidden)
			p.Kind, p.Namespace, p.Name = l.Found[0].Kind, l.Found[0].Namespace, l.Found[0].Name
		}
	}
	object, err := readObject(p)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	var pods []*cluster.Pod
	var replicaSets []string
	if snap != nil {
		pods, replicaSets = serviceresolve.Of(snap).PodsOwnedBy(p.Namespace, p.Kind, p.Name)
		brief.PodsStatus, brief.Pods = "ok", podsOfWorkload(snap, p, pods, now)
		if !snap.OwnedPodsCollected(p.Kind) {
			brief.PodsStatus = "stale"
			brief.Pods.Note = "这一轮没采到 Pod 的列表，这里是上一轮的（或空的）：现在是不是这样不知道"
		}
	}
	if toolkit.FieldAllowed(ctx, eventsAccess) {
		brief.WarningEvents = workloadEvents(ctx, d.Events, clusterID, p, pods, replicaSets, now)
	} else {
		brief.WarningEventsHidden = true
	}
	if !toolkit.FieldAllowed(ctx, podLogsAccess) {
		brief.LogTailsHidden = true
		return prependFields(brief, object)
	}
	if brief.LogTails, err = workloadLogTails(ctx, d, clusterID, pods, now); err != nil {
		return "", err
	}
	full, err := prependFields(brief, object)
	if err != nil || len(brief.LogTails) == 0 {
		return full, err
	}
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		inv.RecordIncluded(toolkit.LabelContainerLogs)
	}
	kept := brief
	kept.LogTails = slices.Clone(brief.LogTails)
	for i := range kept.LogTails {
		kept.LogTails[i].PreviousRun, kept.LogTails[i].CurrentRun = logsNotStoredText, logsNotStoredText
	}
	stored, err := prependFields(kept, object)
	if err != nil {
		return "", err
	}
	return toolkit.WithStored(full, stored)
}

// prependFields 把几项加在对象的最前面（超过上限被截断时先丢的是对象后面的字段）；对象原来的字段原样
func prependFields(brief workloadBrief, object string) (string, error) {
	head, err := json.Marshal(brief)
	if err != nil {
		return "", err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(object), &fields); err != nil {
		return "", fmt.Errorf("解析工作负载对象失败: %w", err)
	}
	rest := bytes.TrimSpace([]byte(object))
	if len(fields) == 0 {
		return string(head), nil
	}
	out := append(head[:len(head)-1:len(head)-1], ',')
	return string(append(out, rest[1:]...)), nil
}

func podsOfWorkload(snap *cluster.ClusterSnapshot, p queryClusterParams, pods []*cluster.Pod, now time.Time) *workloadPods {
	out := &workloadPods{AsOf: snap.FetchedAt.UTC(), Total: len(pods), Items: []podLine{}, Probes: probesOf(snap, p)}
	sorted := slices.Clone(pods)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if ra, rb := recentlyRestarted(a, now), recentlyRestarted(b, now); ra != rb {
			return ra
		}
		if pa, pb := podHasProblem(a, now), podHasProblem(b, now); pa != pb {
			return pa
		}
		if a.Status.Restarts != b.Status.Restarts {
			return a.Status.Restarts > b.Status.Restarts
		}
		return a.Summary.Name < b.Summary.Name
	})
	for _, pod := range sorted {
		problem := podHasProblem(pod, now)
		if problem {
			out.WithProblems++
		}
		if len(out.Items) < maxDescribedPods && (problem || len(sorted) <= maxDescribedPods) {
			out.Items = append(out.Items, podLineOf(pod, now))
			continue
		}
		out.NotListed++
		if problem {
			out.NotListedWithProblems++
		}
	}
	return out
}

func recentlyRestarted(p *cluster.Pod, now time.Time) bool {
	_, ok := p.RecentRestart(now.Add(-workloadRecentWindow))
	return ok
}

// podHasProblem 没就绪（正常结束的不算）、近 24 小时重启过、正在被删除、或有容器停在某个原因上
func podHasProblem(p *cluster.Pod, now time.Time) bool {
	if p.IsSucceeded() {
		return false
	}
	if !p.IsRunning() || p.Summary.DeletionTimestamp != nil || recentlyRestarted(p, now) {
		return true
	}
	return slices.ContainsFunc(p.Containers, func(c cluster.PodContainerDetail) bool { return !c.Ready || c.StateReason != "" })
}

func podLineOf(p *cluster.Pod, now time.Time) podLine {
	line := podLine{Name: p.Summary.Name, Node: p.Summary.NodeName, Phase: p.Status.Phase, Reason: p.Status.Reason, Ready: p.Status.Ready,
		CreatedAt: p.Summary.CreatedAt.UTC(), Deleting: p.Summary.DeletionTimestamp != nil, RestartsTotal: p.Status.Restarts,
		Restarts24h: restarts24hOf(p, now), Containers: []containerLine{}}
	for i := range p.Containers {
		c := &p.Containers[i]
		cl := containerLine{Name: c.Name, State: c.State, StateReason: c.StateReason, Ready: c.Ready, Restarts: c.RestartCount, Requests: c.Requests, Limits: c.Limits}
		if c.LastTerminationReason != "" || c.LastTerminationTime != "" {
			cl.LastTermination = &terminationLine{Reason: c.LastTerminationReason, ExitCode: c.LastTerminationExitCode, At: c.LastTerminationTime}
		}
		line.Containers = append(line.Containers, cl)
	}
	return line
}

// restarts24hOf 近 24 小时重启几次（RecentRestart 与「近 24 小时重启过」各处同一个判断）
func restarts24hOf(p *cluster.Pod, now time.Time) recentRestarts {
	exact := func(n int) recentRestarts { return recentRestarts{Count: &n} }
	total := int(p.Status.Restarts)
	cutoff := now.Add(-workloadRecentWindow)
	at, recent := p.RecentRestart(cutoff)
	switch {
	case !recent:
		return exact(0)
	case !p.Summary.CreatedAt.IsZero() && p.Summary.CreatedAt.After(cutoff):
		return exact(total) // 这个实例建出来还不到 24 小时：累计的就是
	case at.IsZero():
		return recentRestarts{Note: fmt.Sprintf("累计重启过 %d 次，最后一次在什么时候没有记录，近 24 小时几次不知道", total)}
	}
	one := 1
	return recentRestarts{AtLeast: &one, Note: fmt.Sprintf("最近一次在 %s；K8s 只留累计次数（%d 次）与最近一次，近 24 小时确切几次不知道", at.UTC().Format(time.RFC3339), total)}
}

// probesOf 模板里各容器的探针配置，写成一句；没配的写「没配」
func probesOf(snap *cluster.ClusterSnapshot, p queryClusterParams) []containerProbes {
	var tpl *cluster.PodTemplate
	switch p.Kind {
	case "Deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == p.Namespace && d.Summary.Name == p.Name {
				tpl = &d.Template
			}
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == p.Namespace && s.Summary.Name == p.Name {
				tpl = &s.Template
			}
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			if s := &snap.DaemonSets[i]; s.Summary.Namespace == p.Namespace && s.Summary.Name == p.Name {
				tpl = &s.Template
			}
		}
	}
	out := []containerProbes{}
	if tpl == nil {
		return out
	}
	for i := range tpl.Containers {
		c := &tpl.Containers[i]
		out = append(out, containerProbes{Container: c.Name, Liveness: probeText(c.LivenessProbe), Readiness: probeText(c.ReadinessProbe), Startup: probeText(c.StartupProbe)})
	}
	return out
}

func probeText(p *cluster.Probe) string {
	if p == nil {
		return "没配"
	}
	port := "端口按名字写的，见 spec"
	if p.Port > 0 {
		port = fmt.Sprintf("端口 %d", p.Port)
	}
	var how string
	switch p.Type {
	case "httpGet":
		how = "HTTP GET " + p.Path + "（" + port + "）"
	case "tcpSocket":
		how = "TCP 连接（" + port + "）"
	case "exec":
		how = "执行命令 " + p.Command
	default:
		how = "方式见 spec"
	}
	return fmt.Sprintf("%s；启动后等 %d 秒，每 %d 秒一次，超时 %d 秒，连续失败 %d 次算不过", how, p.InitialDelaySeconds, p.PeriodSeconds, p.TimeoutSeconds, p.FailureThreshold)
}

// workloadEvents 近 24 小时这个工作负载、它的 ReplicaSet 与各 Pod（含已删掉的）的 Warning 事件，同一原因、同一类消息合成一条（累计多的在前）
func workloadEvents(ctx context.Context, events EventLogReader, clusterID string, p queryClusterParams, pods []*cluster.Pod, replicaSets []string, now time.Time) *mergedEvents {
	out := &mergedEvents{SinceHours: int(workloadRecentWindow / time.Hour), Items: []mergedEventLine{}, Status: "unavailable"}
	if events == nil {
		return out
	}
	rows, err := events.ListByCluster(ctx, clusterID, database.EventQueryOpts{Since: now.Add(-workloadRecentWindow), Limit: eventHistoryScanLimit})
	if err != nil {
		return out
	}
	out.Status = "ok"
	type group struct {
		line    mergedEventLine
		objects map[string]bool
	}
	groups := map[string]*group{}
	var order []string
	for _, ev := range rows {
		if ev.InvolvedNamespace != p.Namespace || !ownsEventObject(p, pods, replicaSets, ev) {
			continue
		}
		// 消息里常带着对象自己的名字：去掉它再归类，几个 Pod 的同一件事才合得到一条
		key := ev.Reason + "\x00" + cluster.EventMessageClass(strings.ReplaceAll(ev.Message, ev.InvolvedName, ""))
		g := groups[key]
		if g == nil {
			g = &group{line: mergedEventLine{Reason: ev.Reason, FirstSeen: ev.FirstTimestamp}, objects: map[string]bool{}}
			groups[key] = g
			order = append(order, key)
		}
		g.objects[ev.InvolvedKind+"/"+ev.InvolvedName] = true
		g.line.Count += ev.Count
		if ev.FirstTimestamp.Before(g.line.FirstSeen) {
			g.line.FirstSeen = ev.FirstTimestamp
		}
		if !ev.LastTimestamp.Before(g.line.LastSeen) {
			g.line.LastSeen, g.line.Message, g.line.Object = ev.LastTimestamp, ev.Message, ev.InvolvedKind+" "+ev.InvolvedName
		}
	}
	for _, key := range order {
		g := groups[key]
		g.line.Objects = len(g.objects)
		out.Items = append(out.Items, g.line)
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return out.Items[i].Count > out.Items[j].Count })
	if len(out.Items) > maxWorkloadEvents {
		out.NotListed = len(out.Items) - maxWorkloadEvents
		out.Items = out.Items[:maxWorkloadEvents]
	}
	return out
}

// ownsEventObject 事件的对象是不是这个工作负载的：它自己、它的 ReplicaSet、现在的 Pod；已删掉的 Pod 按名字认
// （Deployment：ReplicaSet 名后面一段；StatefulSet：后面是编号；DaemonSet：后面一段）
func ownsEventObject(p queryClusterParams, pods []*cluster.Pod, replicaSets []string, ev *database.ClusterEvent) bool {
	switch ev.InvolvedKind {
	case p.Kind:
		return ev.InvolvedName == p.Name
	case "ReplicaSet":
		return slices.Contains(replicaSets, ev.InvolvedName)
	case "Pod":
		if slices.ContainsFunc(pods, func(pod *cluster.Pod) bool { return pod.Summary.Name == ev.InvolvedName }) {
			return true
		}
		i := strings.LastIndex(ev.InvolvedName, "-")
		if i < 0 {
			return false
		}
		owner, suffix := ev.InvolvedName[:i], ev.InvolvedName[i+1:]
		if p.Kind == "Deployment" {
			return slices.Contains(replicaSets, owner)
		}
		numbered := suffix != "" && strings.Trim(suffix, "0123456789") == ""
		return owner == p.Name && (p.Kind != "StatefulSet" || numbered)
	}
	return false
}

// workloadLogTails 近 24 小时终止过的容器（最近的在前，最多 maxWorkloadLogPods 个）上一次运行与现在运行的日志末尾；
// 与 get_logs 同一条指令，读不到的写明读不到。没有下发者（ctx 里没有替谁做）时报错
func workloadLogTails(ctx context.Context, d Deps, clusterID string, pods []*cluster.Pod, now time.Time) ([]logTail, error) {
	type target struct {
		pod       *cluster.Pod
		container string
		at        time.Time
	}
	var targets []target
	for _, p := range pods {
		for i := range p.Containers {
			if at, ok := p.Containers[i].LastTerminatedAt(); ok && p.Containers[i].RestartCount > 0 && now.Sub(at) <= workloadRecentWindow {
				targets = append(targets, target{pod: p, container: p.Containers[i].Name, at: at})
			}
		}
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].at.After(targets[j].at) })
	targets = targets[:min(len(targets), maxWorkloadLogPods)]
	out := make([]logTail, len(targets))
	read := func(ctx context.Context, t target, previous bool, tail int64) (string, error) {
		text, err := runCommand(ctx, d, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionGetLogs, TargetKind: "Pod",
			TargetNamespace: t.pod.Summary.Namespace, TargetName: t.pod.Summary.Name, Source: command.SourceAI,
			Params: command.GetLogsParams{Container: t.container, TailLines: tail, Previous: previous}.ToParams()})
		if errors.Is(err, ErrNoIssuer) {
			return "", err
		}
		if err != nil {
			return "（没读到这一次运行的日志，不是没有日志）", nil
		}
		if strings.TrimSpace(text) == "" {
			return "（这一次运行没有输出日志）", nil
		}
		return lastRunes(text, maxLogTailRunes), nil
	}
	g, gctx := errgroup.WithContext(ctx)
	for i, t := range targets {
		out[i] = logTail{Pod: t.pod.Summary.Name, Container: t.container, TerminatedAt: t.at.UTC().Format(time.RFC3339)}
		g.Go(func() (err error) { out[i].PreviousRun, err = read(gctx, t, true, workloadLogPreviousTail); return err })
		g.Go(func() (err error) { out[i].CurrentRun, err = read(gctx, t, false, workloadLogCurrentTail); return err })
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// lastRunes 只留最后 max 个字符（日志看末尾）；截掉了前面时写明
func lastRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return "…（前面的已截掉）" + string(r[len(r)-max:])
}
