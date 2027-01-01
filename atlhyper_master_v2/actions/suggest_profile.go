package actions

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
)

// 服务慢而 CPU 不高 → 建议抓一次协程剖析（只由规则提，2 档以上；方案由 PlanService.ProposeProfile 建）。
// 时间多半花在等待上（锁、连接池、下游），协程剖析能看到停在哪。门槛：
//   - 事件里有这个服务的延迟类信号（aiops.IsLatencySignal，与成功条件共用）；
//   - 事件的源头就是它自己（服务、它的工作负载或 Pod；源头是下游时抓它只会看到都在等下游）；
//   - 它每个 Pod 的 CPU 都不到上限的 profileCPUMaxPct（没写上限的按申请算，两样都没写、或没有用量的不判）；
//   - 它有带剖析端口、在运行的 Pod（与服务详情剖析页签同一个判断）。

// profileCPUMaxPct 「CPU 不高」的门槛（占上限的百分比；后端参数，随理由下发）
const profileCPUMaxPct = 50

const (
	suggestQueueSize = 64
	// suggestSettle 事件变化之后等这么久再判：信号经写队列落库，变化发出时可能还没写进去
	suggestSettle  = 10 * time.Second
	suggestTimeout = 30 * time.Second
	// dropLogEvery 队列满丢弃时最多这么久记一次日志
	dropLogEvery = time.Minute
)

// profileProposer 建抓剖析的方案（PlanService 满足）
type profileProposer interface {
	ProposeProfile(ctx context.Context, clusterID, incidentID string, change model.PlanChange, reason model.Phrase) (*model.ActionPlan, error)
}

// ProfileTargetReader 一个服务里能抓的 Pod（profiles.Service 满足）
type ProfileTargetReader interface {
	Targets(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileTargets, error)
}

// ProfileSuggestDeps 判门槛要的数
type ProfileSuggestDeps struct {
	Policy    PolicySource
	Signals   IncidentSignalReader
	Snapshots SnapshotReader
	Targets   ProfileTargetReader
	Baselines BaselineReader // 可选：没有时理由里不写「比平时慢几倍」
}

// ProfileSuggester 事件升级、复发时判一次。OnTransition 由引擎在持锁时同步调用：只放进有界队列（满了丢弃、计数、限频记日志）；
// 后台一个协程逐条处理，受 Stop 取消
type ProfileSuggester struct {
	planner profileProposer
	deps    ProfileSuggestDeps
	now     func() time.Time

	queue       chan queuedTransition
	dropped     atomic.Int64
	lastDropLog atomic.Int64

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type queuedTransition struct {
	t  aiops.IncidentTransition
	at time.Time
}

// NewProfileSuggester 创建建议规则；Start 之后才处理
func NewProfileSuggester(planner profileProposer, deps ProfileSuggestDeps) *ProfileSuggester {
	ctx, cancel := context.WithCancel(context.Background())
	return &ProfileSuggester{planner: planner, deps: deps, now: time.Now, queue: make(chan queuedTransition, suggestQueueSize), ctx: ctx, cancel: cancel}
}

// OnTransition 引擎的订阅回调：升级为事件中、复发时入队，别的不管
func (s *ProfileSuggester) OnTransition(t aiops.IncidentTransition) {
	if t.Expected != nil {
		return // 计划内的中断不提方案
	}
	overdue := t.Kind == aiops.TransitionExpectedOverdue && t.ToState == aiops.StateIncident // 转成正常故障：补上升级那一次
	if t.Kind != aiops.TransitionEscalated && t.Kind != aiops.TransitionRecurred && !overdue {
		return
	}
	t.Members = append([]string(nil), t.Members...) // 成员切片可能被引擎复用
	select {
	case s.queue <- queuedTransition{t: t, at: s.now()}:
	default:
		n := s.dropped.Add(1)
		now := s.now().UnixNano()
		if last := s.lastDropLog.Load(); now-last >= int64(dropLogEvery) && s.lastDropLog.CompareAndSwap(last, now) {
			log.Warn("抓剖析建议的队列满了，丢掉这次事件变化", "incident", t.IncidentID, "droppedTotal", n)
		}
	}
}

// Dropped 队列满丢掉的次数
func (s *ProfileSuggester) Dropped() int64 { return s.dropped.Load() }

// Start 启动后台协程
func (s *ProfileSuggester) Start() {
	log.Info("抓剖析建议已启动：事件升级、复发时判「服务慢而 CPU 不高」", "cpuMaxPct", profileCPUMaxPct, "settle", suggestSettle.String())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			select {
			case <-s.ctx.Done():
				return
			case item := <-s.queue:
				if wait := item.at.Add(suggestSettle).Sub(s.now()); wait > 0 {
					timer := time.NewTimer(wait)
					select {
					case <-s.ctx.Done():
						timer.Stop()
						return
					case <-timer.C:
					}
				}
				s.handle(item.t)
			}
		}
	}()
}

// Stop 停下后台协程，等手上这一条做完
func (s *ProfileSuggester) Stop() {
	s.cancel()
	s.wg.Wait()
}

// handle 一次事件变化：2 档以上才看；每个出过延迟信号的服务判一次，满足就建方案（同一事件同一服务只建一次，由 ProposeProfile 保证）
func (s *ProfileSuggester) handle(t aiops.IncidentTransition) {
	ctx, cancel := context.WithTimeout(s.ctx, suggestTimeout)
	defer cancel()
	policy, err := s.deps.Policy.PlanPolicy(ctx)
	if err != nil {
		log.Warn("读档位失败，这次不判抓剖析", "incident", t.IncidentID, "err", err)
		return
	}
	if !policy.Propose {
		return
	}
	signals, err := s.deps.Signals.GetSignals(ctx, t.IncidentID)
	if err != nil {
		log.Warn("读事件信号失败，这次不判抓剖析", "incident", t.IncidentID, "err", err)
		return
	}
	services := slowServices(signals)
	if len(services) == 0 {
		return
	}
	snap, err := s.deps.Snapshots.GetSnapshot(t.ClusterID)
	if err != nil || snap == nil {
		log.Warn("读快照失败，这次不判抓剖析", "incident", t.IncidentID, "err", err)
		return
	}
	root := t.RootCause
	if root == "" {
		root = t.SubjectKey
	}
	for _, svc := range services {
		targets, err := s.deps.Targets.Targets(ctx, t.ClusterID, svc.namespace, svc.name, svc.env())
		if err != nil {
			log.Warn("读能抓的 Pod 失败，这个服务不判", "incident", t.IncidentID, "service", svc.name, "err", err)
			continue
		}
		in := suggestInput{Namespace: svc.namespace, Service: svc.name, Env: svc.env(), RootCause: root, Members: t.Members, Snap: snap, Targets: targets}
		in.P99Now, in.P99Usual = s.p99(t.ClusterID, svc, snap)
		out, ok := shouldSuggest(in)
		if !ok {
			continue
		}
		plan, err := s.planner.ProposeProfile(ctx, t.ClusterID, t.IncidentID, out.change, out.reason)
		if err != nil && !errors.Is(err, model.ErrPlanTargetBusy) {
			log.Warn("建抓剖析的方案失败", "incident", t.IncidentID, "service", svc.name, "err", err)
			continue
		}
		if plan != nil {
			log.Info("服务慢而 CPU 不高：建议抓一次协程剖析", "incident", t.IncidentID, "service", svc.name, "plan", plan.ID, "status", plan.Status)
		}
	}
}

// p99 服务现在的 P99 与平时的（基线 EMA，点数够了才算）；不知道为 0
func (s *ProfileSuggester) p99(clusterID string, svc serviceRef, snap *cluster.ClusterSnapshot) (now, usual float64) {
	if snap.OTel != nil {
		env := svc.env()
		for _, a := range snap.OTel.APMServices {
			if a.Namespace == svc.namespace && a.Name == svc.name && (env == nil || a.Environment == *env) {
				now = a.P99Ms
			}
		}
	}
	if s.deps.Baselines == nil {
		return now, 0
	}
	if b := s.deps.Baselines.GetBaseline(clusterID, svc.key()); b != nil {
		for _, st := range b.States {
			if st != nil && st.MetricName == aiops.MetricAPMP99Latency && st.Count > int64(aiops.ColdStartMinCount) {
				usual = st.EMA
			}
		}
	}
	return now, usual
}

// serviceRef 信号里的服务实体：键原样留着（带环境），命名空间与服务名供剖析与按名字的查找用
type serviceRef struct{ namespace, name, entityKey string }

func (r serviceRef) key() string { return r.entityKey }

// env 键里带的环境；不带（没报环境，或环境进键之前开的事件）时为 nil：不分环境认 Pod，与以前一样
func (r serviceRef) env() *string {
	if id, ok := aiops.ParseServiceKey(r.entityKey); ok && id.Env != "" {
		return &id.Env
	}
	return nil
}

// slowServices 事件信号里出过延迟类信号的服务（按出现顺序去重）
func slowServices(signals []*database.AIOpsIncidentSignal) []serviceRef {
	var out []serviceRef
	seen := map[string]bool{}
	for _, sig := range signals {
		if sig == nil || !aiops.IsLatencySignal(sig.Metric) {
			continue
		}
		ns, typ, name := aiops.SplitEntityKey(sig.EntityKey)
		if typ != "service" || name == "" || seen[sig.EntityKey] {
			continue
		}
		seen[sig.EntityKey] = true
		out = append(out, serviceRef{ns, name, sig.EntityKey})
	}
	return out
}

// suggestInput 判一个服务要不要建议抓剖析的全部输入（纯函数 shouldSuggest 用）
type suggestInput struct {
	Namespace, Service string
	Env                *string  // 信号实体键里的环境；nil = 键不带环境（不分环境认，与以前一样）
	RootCause          string   // 事件的源头（实体键）
	Members            []string // 事件成员（优先抓它们）
	Snap               *cluster.ClusterSnapshot
	Targets            *model.ProfileTargets
	P99Now, P99Usual   float64 // 毫秒；0 = 不知道
}

type suggestion struct {
	change model.PlanChange
	reason model.Phrase
}

// shouldSuggest 门槛见文件头；满足时给出改动（抓哪个 Pod）与理由
func shouldSuggest(in suggestInput) (suggestion, bool) {
	if in.Snap == nil || in.Targets == nil || !in.Targets.Instrumented {
		return suggestion{}, false
	}
	target := serviceresolve.Of(in.Snap).ResolveServiceEnv(in.Namespace, in.Service, in.Env)
	if target.Workload == "" || len(target.Pods) == 0 {
		return suggestion{}, false
	}
	// 方案的对象是服务背后的 K8s 工作负载：命名空间取它的 K8s 落点（与抓剖析的指令发往的命名空间同一个）
	k8sNs := target.K8sNamespace
	if k8sNs == "" {
		k8sNs = in.Namespace
	}
	if !ownSource(in.RootCause, in.Namespace, in.Service, target) {
		return suggestion{}, false
	}
	maxPct, of := 0.0, "limit"
	for _, p := range target.Pods {
		pct, by, ok := podCPUPct(p)
		if !ok || pct >= profileCPUMaxPct {
			return suggestion{}, false
		}
		maxPct = math.Max(maxPct, pct)
		if by == "request" {
			of = "request"
		}
	}
	pod := choosePod(in.Targets, in.Members, k8sNs)
	if pod == "" {
		return suggestion{}, false
	}
	params := map[string]any{"service": in.Service, "cpuPct": int(math.Round(maxPct)), "cpuOf": of, "cpuMaxPct": profileCPUMaxPct}
	code := phrases.CodePlanReasonSlowCPULowNoUsual
	if in.P99Usual > 0 && in.P99Now > in.P99Usual {
		code = phrases.CodePlanReasonSlowCPULow
		params["times"] = math.Round(in.P99Now/in.P99Usual*10) / 10
		params["usualMs"] = math.Round(in.P99Usual*10) / 10
	}
	return suggestion{
		change: model.PlanChange{Kind: model.ChangeCaptureProfile, Target: model.PlanTarget{Kind: target.Kind, Namespace: k8sNs, Name: target.Workload},
			Service: in.Service, ServiceNamespace: &in.Namespace, Environment: in.Env, Pod: pod, ProfileKind: command.ProfileGoroutine},
		reason: model.NewPhrase(code, params),
	}, true
}

// ownSource 事件的源头是不是这个服务自己：服务实体、它的工作负载或它名下的 Pod
func ownSource(root, namespace, service string, target serviceresolve.ServiceTarget) bool {
	if root == "" {
		return false
	}
	if id, ok := aiops.ParseServiceKey(root); (ok && id.Namespace == namespace && id.Name == service) || root == aiops.EntityKey(target.K8sNamespace, strings.ToLower(target.Kind), target.Workload) {
		return true
	}
	for _, p := range target.Pods {
		if root == aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name) {
			return true
		}
	}
	return false
}

// podCPUPct Pod 的 CPU 用量占上限的百分比（每个容器都写了上限）；不全时按申请（每个容器都写了申请）；
// 两样都不全、或没有用量（metrics-server 没给、写法认不出）时 ok = false
func podCPUPct(p *cluster.Pod) (pct float64, of string, ok bool) {
	if p.Status.CPUUsage == "" || len(p.Containers) == 0 {
		return 0, "", false
	}
	usage, known := kube.ParseCPU(p.Status.CPUUsage)
	if !known {
		return 0, "", false
	}
	sum := func(field func(c cluster.PodContainerDetail) map[string]string) (int64, bool) {
		var total int64
		for _, c := range p.Containers {
			v, ok := kube.ParseCPU(field(c)["cpu"])
			if !ok || v <= 0 {
				return 0, false
			}
			total += v
		}
		return total, true
	}
	if limit, all := sum(func(c cluster.PodContainerDetail) map[string]string { return c.Limits }); all {
		return float64(usage) / float64(limit) * 100, "limit", true
	}
	if request, all := sum(func(c cluster.PodContainerDetail) map[string]string { return c.Requests }); all {
		return float64(usage) / float64(request) * 100, "request", true
	}
	return 0, "", false
}

// choosePod 抓哪个：事件成员里属于这个服务（Pod 的键按 K8s 命名空间）、能抓且在运行的优先；没有时取能抓且在运行的、按名字排第一个
func choosePod(t *model.ProfileTargets, members []string, k8sNamespace string) string {
	for _, m := range members {
		ns, typ, name := aiops.SplitEntityKey(m)
		if typ != "pod" || ns != k8sNamespace {
			continue
		}
		if slices.ContainsFunc(t.Pods, func(p model.ProfileTargetPod) bool { return p.Name == name && p.Ready }) {
			return name
		}
	}
	return pickCapturePod(t, "")
}

// ProposeProfile 见 Planner
func (s *PlanService) ProposeProfile(ctx context.Context, clusterID, incidentID string, change model.PlanChange, reason model.Phrase) (*model.ActionPlan, error) {
	if change.Kind != model.ChangeCaptureProfile || incidentID == "" {
		return nil, fmt.Errorf("%w：只建挂在事件上的抓剖析方案", model.ErrPlanInvalid)
	}
	if err := change.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrPlanInvalid, err)
	}
	policy, err := s.policy.PlanPolicy(ctx)
	if err != nil {
		return nil, fmt.Errorf("读档位: %w", err)
	}
	if !policy.Propose {
		return nil, nil // 1 档以下不建方案
	}
	existing, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, IncidentID: incidentID, Source: model.PlanSourceProfileSuggestion})
	if err != nil {
		return nil, err
	}
	// 同一起事件同一个服务只建一次（不论状态）；环境进键之前建的方案记的是去掉环境的键，当别名一起认
	keys := aiops.ServiceKeyAliases(change.EntityKey())
	for _, r := range existing {
		if slices.Contains(keys, r.TargetKey) {
			return s.Get(ctx, r.ID)
		}
	}
	created, err := s.create(ctx, &model.ActionPlan{ClusterID: clusterID, IncidentID: incidentID, Source: model.PlanSourceProfileSuggestion,
		Change: change, Reason: &reason})
	if err != nil {
		return nil, err
	}
	if policy.AutoApproves(created.Change) {
		s.autoApprove(ctx, created)
	}
	s.sayWaiting(ctx, incidentID, []*model.ActionPlan{created})
	return s.Get(ctx, created.ID)
}
