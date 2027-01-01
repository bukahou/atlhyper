// Package scenarios 只有测试：起一个模拟主控，把几个小时到几天的快照与读数按假时间放进去，看它开了什么事件、告诉了人什么。
//
//   - 台子：snapshot_flow_rig_test.go 起主控（接法从 wiring 取，与正式启动是同一份），detection_world_test.go 造集群，
//     detection_run_test.go 放时间、收事件与通知，detection_score_test.go 对答案
//   - 写好答案的情形在其余的 detection_*；随机生成的在 detection_random_*、detection_more_*、detection_claims_*
//   - 从收快照到通知逐行对照的在 snapshot_flow_*
package scenarios

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/query"
	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	aiopscore "AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/slack"
	"AtlHyper/atlhyper_master/notify/source"
	"AtlHyper/atlhyper_master/notify/template"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/services/servicememory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/wiring"
	"AtlHyper/model/agentproto"
	"AtlHyper/model/command"
)

// flowRig 主控里从收快照到开事件、归组、通知、调查、方案的整条路，按 NewMaster 的次序接起来：真的库与各服务，
// 时钟是 synctest 的假时钟；模型、Agent、发送换成按剧本来的
type flowRig struct {
	t *testing.T
	// language 通知用哪种语言写；nil = 默认
	language template.LanguageSource
	dbPath   string
	script   map[string]flowInvestigation // 主体键 → 查多久、给什么改动

	// incidents 引擎写事件用的库（可以让写入出错、变慢）
	incidents *gatedIncidentRepo
	// probed Agent 的外部探测结果从哪儿查；有它时接上「从外面打不开」「证书快到期」两项自带检测
	probed probes.CommandRunner
	// direct 快照直接交给处理器，不经接口编解码；也不取指令（情形里没有要 Agent 去做的）。检测情形放的份数多，这些占三成
	direct bool
	// remembered 通知设置读过一次就记着（通知每 5 秒读一遍全部设置，带竞态检测时占一半时间）；nil = 每次都读库
	remembered *rememberedSettings

	*flowMaster
	clusters []*flowCluster
	opened   []aiops.IncidentTransition // 自带检测开的、还没恢复的

	mu    sync.Mutex
	lines []flowLine
	// asked 交给模型的每一段话
	asked []string
	// subjects 事件号 → 主体键；waiting 引擎发出、还没交给调查与通知的变化
	subjects map[string]string
	waiting  []flowDelivery
}

// flowDelivery 一条等着交给调查、复盘、通知的变化。一轮走完、按集群与主体排好再交：下游在自己的协程里与这一轮同时跑，
// 直接交的话结果取决于谁先跑到（一起归组的几起数到第几起、归并落没落库），每次不同
type flowDelivery struct {
	key string
	run func()
}

// flowMaster 一个主控进程（重启时整个换掉，库还在）
type flowMaster struct {
	db         *database.DB
	journal    database.RecurrenceJournal
	store      datahub.Store
	bus        mq.CommandBus
	events     *persist.EventPersistService
	workloads  servicememory.Memory
	engine     aiops.Engine
	proc       processor.Processor
	enricher   *investigation.Enricher
	planner    *actions.PlanService
	postmortem *postmortem.Service
	notify     *notify.Manager
	server     *agentsdk.Server
	platform   *platformhealth.Tracker
	telemetry  *telemetrygap.Memory
	clocks     *clockdiff.Memory
	nodeAgents *nodeagents.Memory
	conditions *alertcond.Service      // 没接时为 nil
	capacity   *capacity.Service       // 同上
	releases   *releasecompare.Watcher // 只有要看发布之后的情形才接
	detectors  *detectorswitch.SwitchService
	stopped    bool
}

// flowInvestigation 一次深度分析的剧本
type flowInvestigation struct {
	takes   time.Duration
	changes []string // 各条建议的改动（JSON）
	sure    float64  // 对根本原因有几成把握；0 = 0.9
}

// flowLine 记下的一条变化。同一轮里几个主体的先后不定（逐个评估用的是 map），比对前按时刻、集群、主体稳定排序：
// 同一个主体的各条仍按发出的先后
type flowLine struct {
	at               time.Time
	cluster, subject string
	what             string
	detail           any
}

func (r *flowRig) note(clusterID, subject, what string, detail any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, flowLine{time.Now(), clusterID, subject, what, detail})
}

func (r *flowRig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

// setTestEncryptionKeys 加密密钥是整个进程一份的：几个情形同时放时只设一次
var setTestEncryptionKeys = sync.OnceValue(func() error { return repo.SetEncryptionKeys("test-secret-not-real") })

func newFlowRig(t *testing.T) *flowRig { return newProbedFlowRig(t, nil) }

// newProbedFlowRig probed 不为 nil 时（检测情形）连自带的外部探测检测一起接上，并省掉编解码与反复读设置
func newProbedFlowRig(t *testing.T, probed probes.CommandRunner) *flowRig {
	r := &flowRig{t: t, probed: probed, dbPath: filepath.Join(t.TempDir(), "main.db"), script: map[string]flowInvestigation{}, subjects: map[string]string{}}
	r.flowMaster = &flowMaster{db: sqlitetest.OpenAt(t, r.dbPath)}
	r.must(setTestEncryptionKeys())
	repo.Init(r.db, sqlite.NewDialect())
	r.incidents = &gatedIncidentRepo{AIOpsIncidentRepository: r.db.AIOpsIncident}
	r.seed()
	if probed != nil {
		r.direct, r.remembered, r.language = true, rememberSettings(r.db), sceneLanguage
	}
	t.Cleanup(r.stop) // 半路失败也停干净：假时钟的测试里不许留着协程
	r.assemble()
	return r
}

// seed 设置：一个接收人、3 档加白名单、深度分析自动
func (r *flowRig) seed() {
	ctx, now := r.t.Context(), time.Now().UTC()
	r.must(r.db.NotifyReceiver.Create(ctx, &database.NotifyReceiver{Name: "oncall", Type: "slack", Enabled: true, Config: slack.Config{WebhookURL: "https://hooks.example.com/oncall"}.Stored()}))
	allow, err := json.Marshal([]model.AutonomyRule{{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}}, {Change: model.ChangeScale, TargetKinds: []string{"Deployment"}}})
	r.must(err)
	r.must(r.db.AIAutonomy.SaveWithTriggerMode(ctx, &database.AIAutonomy{ProposePlans: true, AutoExecute: true, AllowlistJSON: string(allow), UpdatedAt: now, UpdatedBy: "alice"}, "", ""))
	for _, b := range []*database.AIRoleBudget{{Role: "background", AutoTriggerMinSeverity: "low"}, {Role: "analysis", AutoTriggerMinSeverity: "low", AutoTriggerMode: "auto"}} {
		b.DailyResetAt, b.MonthlyResetAt = &now, &now
		r.must(r.db.AIRoleBudget.Upsert(ctx, b))
	}
}

// assemble 按 NewMaster 的次序建一个主控进程并启动
func (r *flowRig) assemble() {
	m, ctx := r.flowMaster, context.Background()
	db := m.db
	m.store = datahub.NewStore(datahub.Config{HeartbeatExpire: 45 * time.Second, SnapshotRetention: 15 * time.Minute})
	m.bus = mq.NewCommandBus()
	m.events = persist.NewEventPersistService(m.store, db.Event, persist.EventPersistConfig{RetentionDays: 30, MaxCount: 100000, CleanupInterval: time.Hour})
	routes := persist.NewRouteUpdater(db.SLO)
	recorder := record.NewChangeRecorder(m.store, db.ChangeEvents).WithCommands(db.Command).WithNodeBoots(db.NodeBoots)
	journal, err := wiring.OpenRecurrenceJournal(r.dbPath)
	r.must(err)
	m.journal = journal
	detectors, err := wiring.NewDetectorSwitches(ctx, db.NotifyDetector, 45*time.Second)
	r.must(err)
	m.detectors = detectors
	m.platform, m.telemetry, m.clocks, m.nodeAgents = platformhealth.NewTracker(), telemetrygap.NewMemory(), clockdiff.NewMemory(), nodeagents.NewMemory()
	m.engine = aiopscore.NewEngine(aiopscore.EngineConfig{RecurrenceJournal: journal, Detectors: detectors, Store: m.store, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline,
		IncidentRepo: r.incidents, NewUsuals: db.NewUsuals, MemoryTrends: db.MemoryTrends, FlushInterval: 2 * time.Hour, NodeReboots: recorder, Platform: m.platform, Telemetry: m.telemetry, Releases: recorder, Expected: wiring.InterruptionSources(db, m.store, recorder)})
	entryPaths := wiring.NewEntryPaths(db, m.store, m.engine)
	m.releases = watchScene(r.probed, m, recorder)
	m.workloads = servicememory.NewServiceWorkloadMemory(db.TracedServiceWorkloads)
	m.proc = processor.NewProcessor(processor.Config{Store: m.store, Enricher: processor.ChainEnrichers(m.workloads, m.clocks, m.nodeAgents), OnSnapshotReceived: func(clusterID string) {
		if err := m.events.Sync(clusterID); err != nil {
			r.t.Logf("事件同步：%v", err)
		}
		if err := routes.Sync(m.store, clusterID); err != nil {
			r.t.Logf("路由映射：%v", err)
		}
		m.engine.OnSnapshot(clusterID)
		recorder.OnSnapshot(clusterID)
	}})
	if hours, ok := r.probed.(aiops.ServiceHourReader); ok { // 假集群给得出按小时的统计
		m.engine.SetServiceHours(hours)
	}
	if r.probed != nil {
		probeSvc := probes.NewProbeService(db.ProbeTarget, db.ProbeOpened, db.SLO, r.probed, m.store).WithReach(db.ProbeAnswered, db.ProbeOutside)
		m.engine.SetProbeFailures(probeSvc)
		m.conditions = alertcond.NewConditionService(db.AlertConditions, m.engine, m.store)
		m.engine.SetConditionClearing(m.conditions)
		m.conditions.SetProbes(probeSvc)
		m.conditions.SetExpected(m.engine)
		m.conditions.SetDetectors(detectors, m.store)
		wireSceneMiddleware(m.conditions, m.store, db.Settings)
		if disks, ok := r.probed.(dailyDisks); ok && disks.hasDataDisks() { // 假集群给得出各块盘每天的用量
			m.capacity = capacity.NewCapacityService(db.CapacityResult, dailyDiskRunner{disks}, m.store, m.store, nil, nil, capacity.Config{Params: model.DefaultCapacityParams(), RefreshEvery: 10 * time.Minute})
			m.conditions.SetDisks(m.capacity)
		}
	}
	cmdOps := operations.NewCommandService(m.bus, db.Command, wiring.StorePresence{Store: m.store})
	m.enricher = investigation.NewEnricher(casefile.Sources{
		IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport, Store: m.store, Events: db.Event,
		AnalysisLevel: 2, AnalysisAllow: func(string) bool { return true },
	}, &flowAI{rig: r})
	m.enricher.SetMaxAutoInvestigations(1)
	m.enricher.EnableBackgroundTrigger(db.AIRoleBudget, time.UTC)
	autonomy := actions.NewAutonomyService(db.AIAutonomy, db.AIRoleBudget, model.AutonomyLimits{MaxAutoInvestigations: 1})
	m.enricher.SetAutoModelGate(autonomy)
	m.planner = actions.NewPlanService(db.ActionPlans, cmdOps, m.store, db.AIOpsIncident, autonomy, db.Audit)
	m.planner.SetCriteriaSources(actions.CriteriaSources{Signals: db.AIOpsIncident, Baselines: m.engine})
	m.planner.SetIncidentTimeline(db.AIOpsIncident)
	m.planner.SetCommandRecords(db.Command)
	m.planner.SetIncidentRouting(actions.IncidentRouting{Entities: db.AIOpsIncident, Reports: db.AIReport})
	m.planner.SetAutoGuard(actions.AutoGuard{Records: db.AIOpsIncident, Graph: m.engine})
	m.enricher.SetPlanSink(m.planner)
	m.enricher.SetPlanSource(m.planner)
	m.enricher.SetCoGroups(m.engine)
	m.enricher.SetLinks(m.engine)
	m.enricher.SetIncidentDetails(m.engine)
	m.enricher.SetChanges(query.NewChangeQuery(db.ChangeEvents, db.Command, nil))
	m.enricher.SetEntryPaths(entryPaths)
	m.postmortem = postmortem.NewPostmortemService(postmortem.Deps{Repo: db.Postmortems, Incidents: m.engine, Deliveries: db.NotifyDelivery, Users: db.User, Drafter: m.enricher, Level: autonomy, Reports: db.AIReport})
	m.server = agentsdk.NewServer(agentsdk.Config{CommandTimeout: time.Millisecond, Bus: m.bus, Processor: m.proc, CmdRepo: db.Command, Gate: m.planner, NoteReceipt: actions.NoteLateReceipt, AuthMode: agentsdk.AuthModeOff})
	notifyRepos := wiring.NotifyPipelineRepos(db, m.engine)
	if r.remembered != nil {
		r.remembered.into(&notifyRepos)
	}
	m.notify, err = notify.NewAlertManager(notify.Config{Repos: notifyRepos, SMTP: db.NotifySMTP, Agents: m.store, PublicURL: "https://atlhyper.example.com", Language: r.language,
		PipelineTickInterval: 5 * time.Second, HeartbeatCheckInterval: 22 * time.Second, HeartbeatOfflineAfter: 45 * time.Second, Telemetry: m.telemetry, Clocks: m.clocks, NodeAgents: m.nodeAgents, TraceShare: m.engine.(source.TraceShareReader), Missed: missedInScene(r.probed), Sender: flowSender{r}})
	r.must(err)
	m.planner.SubscribeActivity(m.notify.OnIncidentActivity)
	r.record()

	r.must(m.store.Start())
	r.must(m.bus.Start())
	r.must(m.events.Start())
	// 各个定时循环错开几秒启动，不与快照（整 10 秒）落在同一刻：同一刻的几件事谁先做不定
	r.must(m.notify.Start())
	time.Sleep(2 * time.Second)
	r.must(m.engine.Start(ctx))
	m.enricher.ResumeAutoInvestigations(ctx)
	time.Sleep(time.Second)
	if m.capacity != nil {
		m.capacity.Start()
		time.Sleep(time.Second)
	}
	if m.conditions != nil {
		r.must(m.conditions.Start())
	}
	m.planner.Start()
	m.workloads.Start(ctx)
	r.settle()
}

// record 引擎发出的各种变化都记下，再排着交给下游（与 NewMaster 接的几处相同）
func (r *flowRig) record() {
	m := r.flowMaster
	r.engine.SubscribeTransitions(func(t aiops.IncidentTransition) {
		r.note(t.ClusterID, t.SubjectKey, "transition "+string(t.Kind), t)
		r.wait(t.ClusterID, t.IncidentID, t.SubjectKey, func() {
			m.enricher.OnIncidentTransition(t)
			m.postmortem.OnIncidentTransition(t)
			m.notify.OnIncidentTransition(t)
		})
	})
	r.engine.SubscribeLinks(func(l aiops.IncidentLink) {
		r.note(l.ClusterID, l.IncidentID, "link", l)
		r.wait(l.ClusterID, l.IncidentID, l.Subject, func() { m.notify.OnIncidentLink(l) })
	})
	r.engine.SubscribeImpacts(func(u aiops.IncidentAffectedUpdate) {
		r.note(u.ClusterID, u.IncidentID, "impacts", u)
		r.wait(u.ClusterID, u.IncidentID, "", func() { m.notify.OnIncidentImpacts(u) })
	})
	r.engine.SubscribeCoGroups(func(c aiops.IncidentCoGroupMember) {
		r.note(c.ClusterID, c.IncidentID, "cogroup", c)
		r.wait(c.ClusterID, c.IncidentID, c.Subject, func() {
			m.enricher.OnCoGroupMember(c)
			m.notify.OnIncidentCoGroup(c)
		})
	})
}

func (r *flowRig) wait(clusterID, incidentID, subject string, run func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if subject == "" {
		subject = r.subjects[incidentID]
	}
	r.subjects[incidentID] = subject
	r.waiting = append(r.waiting, flowDelivery{clusterID + "\x00" + subject, run})
}

// settle 等引擎这一轮走完，再把排着的变化一条一条交给下游，各等它做完
func (r *flowRig) settle() {
	synctest.Wait()
	r.mu.Lock()
	list := r.waiting
	r.waiting = nil
	r.mu.Unlock()
	slices.SortStableFunc(list, func(a, b flowDelivery) int { return strings.Compare(a.key, b.key) })
	for _, d := range list {
		d.run()
		synctest.Wait()
	}
}

// stop 按 Master.Stop 的次序停下
func (r *flowRig) stop() {
	m := r.flowMaster
	if m.stopped || m.notify == nil {
		return
	}
	m.stopped = true
	r.must(m.server.Stop())
	if s, ok := m.proc.(interface{ Stop() }); ok {
		s.Stop()
	}
	m.workloads.Stop()
	if m.conditions != nil {
		m.conditions.Stop()
	}
	if m.capacity != nil {
		m.capacity.Stop()
	}
	r.must(m.engine.Stop())
	m.enricher.Stop()
	m.postmortem.Stop()
	m.planner.Stop()
	m.notify.Stop()
	r.must(m.events.Stop())
	r.must(m.bus.Stop())
	r.must(m.store.Stop())
	r.must(m.journal.Close())
}

// restart 主控重启：内存里的都没了，库还在；停机这一段 Agent 送不进来
func (r *flowRig) restart(down time.Duration) {
	r.stop()
	time.Sleep(down)
	r.flowMaster = &flowMaster{db: r.db}
	r.assemble()
}

func (r *flowRig) serve(clusterID, method, path string, body any) *httptest.ResponseRecorder {
	r.t.Helper()
	raw, err := json.Marshal(body)
	r.must(err)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("X-Cluster-ID", clusterID)
	req.Header.Set(agentproto.Header, agentproto.HeaderValue())
	rec := httptest.NewRecorder()
	r.server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		r.t.Fatalf("%s %s：%d %s", method, path, rec.Code, rec.Body)
	}
	return rec
}

// round 各集群的 Agent 各走一轮：报快照与心跳、取指令去做
func (r *flowRig) round() {
	synctest.Wait() // 这一刻到点的定时任务先做完
	for _, c := range r.clusters {
		if c.silent {
			continue
		}
		c.seq++
		if r.direct {
			if snap := c.snapshot(time.Now()); !c.held { // 还在路上的这一轮没有送到，心跳照常
				r.must(r.proc.ProcessSnapshot(context.Background(), c.id, snap))
			}
			r.settle()
			r.must(r.proc.ProcessHeartbeat(c.id, "v1.0.0"))
			r.settle()
			continue
		}
		r.serve(c.id, http.MethodPost, "/agent/snapshot", c.snapshot(time.Now()))
		r.settle()
		r.must(r.proc.ProcessHeartbeat(c.id, "v1.0.0"))
		r.runCommands(c)
		r.settle()
	}
}

// run 每隔 every（对齐到整数倍）走一轮，一共走 total
func (r *flowRig) run(total, every time.Duration) {
	time.Sleep(time.Until(time.Now().Add(every - 1).Truncate(every)))
	for end := time.Now().Add(total); time.Now().Before(end); time.Sleep(time.Until(time.Now().Truncate(every).Add(every))) {
		r.round()
	}
}

// idle 长时间没事：心跳照常，快照隔 every 一份
func (r *flowRig) idle(total, every time.Duration) {
	next := time.Now()
	for end := time.Now().Add(total); time.Now().Before(end); time.Sleep(40 * time.Second) {
		if !time.Now().Before(next) {
			next = next.Add(every)
			r.round()
			continue
		}
		for _, c := range r.clusters {
			if !c.silent {
				r.must(r.proc.ProcessHeartbeat(c.id, "v1.0.0"))
			}
		}
		r.settle()
	}
}

// runCommands Agent 取页面与方案的指令并照做（调副本、重启）
func (r *flowRig) runCommands(c *flowCluster) {
	for {
		var resp struct {
			Command *command.Command `json:"command"`
		}
		r.must(json.Unmarshal(r.serve(c.id, http.MethodGet, "/agent/commands?cluster_id="+c.id+"&topic=ops", nil).Body.Bytes(), &resp))
		cmd := resp.Command
		if cmd == nil {
			return
		}
		a := c.app(cmd.Name)
		r.note(c.id, a.ns+"/deployment/"+a.name, "command "+cmd.Action, cmd.Params)
		switch cmd.Action {
		case command.ActionRestart:
			a.restartedAt = time.Now().UTC().Format(time.RFC3339)
			if a.healsOnRestart {
				a.heal(time.Now())
			}
		case command.ActionScale:
			a.replicas = int32(cmd.Params["replicas"].(float64))
		}
		if !c.mute {
			r.serve(c.id, http.MethodPost, "/agent/result", command.Result{CommandID: cmd.ID, Success: true})
		}
		synctest.Wait()
	}
}

// flowSender 记下发出去的每一条通知
type flowSender struct{ r *flowRig }

func (s flowSender) Send(_ context.Context, receiver *database.NotifyReceiver, msg *channel.Message) error {
	s.r.note("", receiver.Name, "notify", msg.Subject+"\n"+msg.Body)
	return nil
}

// flowAI 按剧本交报告的模型
type flowAI struct {
	ai.AIService
	rig *flowRig
}

func (*flowAI) RouteRole(context.Context, string) (*ai.RoleRoute, error) { return &ai.RoleRoute{}, nil }

func (*flowAI) Tools() *toolkit.Registry { return toolkit.NewRegistry() }

// heard 记下交给模型的话
func (f *flowAI) heard(texts ...string) {
	f.rig.mu.Lock()
	defer f.rig.mu.Unlock()
	f.rig.asked = append(f.rig.asked, texts...)
}

func (f *flowAI) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	f.heard(req.SystemPrompt, req.UserPrompt)
	params := `{"verdict":"likely","likely":"内存上限不够用","basis":["上次退出是内存超限"],"missing":""}`
	if _, err := req.Finish.Call(ctx, "", func(string) bool { return false }, []byte(params)); err != nil {
		return nil, err
	}
	return &ai.CompleteResult{ProviderName: "p", Model: "m"}, nil
}

func (f *flowAI) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	inc, err := f.rig.db.AIOpsIncident.GetByID(ctx, req.IncidentID)
	if err != nil || inc == nil {
		return nil, fmt.Errorf("读事件：%v", err)
	}
	f.rig.note(inc.ClusterID, inc.Subject, "investigate "+req.Agent, req.IncidentID)
	f.heard(req.SystemPrompt, req.UserPrompt)
	plan, ok := f.rig.script[inc.Subject]
	if !ok {
		plan.takes = 63 * time.Second
	}
	select {
	case <-time.After(plan.takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if req.Finish.Name() != report.ReportName {
		return nil, fmt.Errorf("不起草复盘")
	}
	proposals := make([]string, len(plan.changes))
	for i, c := range plan.changes {
		proposals[i] = fmt.Sprintf(`{"title":"处理 %d","rationale":"按依据","change":%s}`, i+1, c)
	}
	// 说的「全部还是一部分」对不上会退回：像真的模型一样改了再交
	for _, extent := range []string{"none", "some", "all"} {
		if err = f.submit(ctx, req, inc, plan, proposals, extent); err == nil {
			return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
		}
	}
	return nil, err
}

func (f *flowAI) submit(ctx context.Context, req *ai.AnalyzeRequest, inc *database.AIOpsIncident, plan flowInvestigation, proposals []string, extent string) error {
	report := fmt.Sprintf(`{"failureExtent": %q, "summary":"内存不够，被反复终止","causes":{"direct":{"statement":"内存超限被终止","entityKey":%q,"confidence":0.95},"root":{"statement":"内存上限不够用","entityKey":%q,"confidence":%g},"gap":"为什么这么设的还不知道"},
		"confirmed":[{"statement":"内存超限","basis":"最近 10 分钟重启 3 次","entityKey":%q,"key":"oom-kill"}],"ruledOut":[],"open":[],"proposals":[%s]}`,
		extent, inc.Subject, inc.Subject, cmp.Or(plan.sure, 0.9), inc.Subject, strings.Join(proposals, ","))
	_, err := req.Finish.Call(ctx, req.ClusterID, req.Allow, []byte(report))
	return err
}
