package database

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ActionPlan 方案的一行（改动、原值、条件以 JSON 存）
type ActionPlan struct {
	ID           string
	ClusterID    string
	IncidentID   string
	Source       string
	ReportID     int64
	Title        string
	Rationale    string
	ChangeJSON   string
	BeforeJSON   string // 空串 = 还没记原值
	CriteriaJSON string
	CriteriaNote string // 条件的说明（model.CriteriaNote*）；没有为空串
	WatchSeconds int
	Reversible   bool
	Status       string
	TargetKey    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ApprovedBy   string
	ApprovedAt   time.Time // 零值 = 没批准
	ReasonJSON   string    // 规则建的方案为什么建（model.Phrase 的 JSON）；其余为空串
	// ApprovalGapsJSON 批准那一刻缺的几项（[]model.PlanNeedGap 的 JSON；"[]" = 都齐）；还没批准、或改版前批准的为空串
	ApprovalGapsJSON string
	// TargetUID / TargetCreatedAt 改的是哪一个对象（建方案时记、批准时重记）：UID 旧版 Agent 不带时为空串；
	// 创建时间读不到为零。改版前的方案两项都没记
	TargetUID       string
	TargetCreatedAt time.Time
	// AfterRollback 改回去之后再盯一段的结果（model.PlanAfterRollback*）；没改回过、升级前就已改回的为空串
	AfterRollback string
	// NeedsVerification 待核实的原因（model.PlanVerify*）；没有为空串。改状态与补记回执时只从空串标上（先标的不改），
	// 只有核实（Verify）能清空
	NeedsVerification string
	// EvidenceJSON 来源的报告里给这条改动当依据的判断（model.PlanEvidence 的 JSON 数组；"[]" = 一条都没有）；
	// 不是调查给的、改版前建的、建的时候没读到报告的为空串
	EvidenceJSON string
}

// ActionPlanStep 方案的一步
type ActionPlanStep struct {
	PlanID    string
	Seq       int
	At        time.Time
	Status    string
	Actor     string
	CommandID string
	Code      string
	// ConfirmedBy 下结论的那一步（达标、没达标要改回）改动生效靠什么确认的（model.PlanConfirmedBy*）；其余的步与改版前的为空串
	ConfirmedBy string
	// UnmetJSON 下结论的那一步哪几条成功条件没达标或没法判（model.PlanCriterionResult 的 JSON 数组）；其余的步与改版前的为空串
	UnmetJSON string
	// DetailJSON 这一步的附带内容（model.PlanStepExtra 的 JSON）；没有为空串
	DetailJSON string
}

// ActionPlanQuery 方案列表的条件；空字段 = 不限（Limit 为 0 也是不限：拿结果做判断的入口不会漏，要限条数的历史展示自己给）
type ActionPlanQuery struct {
	ClusterID  string
	IncidentID string
	// IncidentIDs 挂在这几起事件之一上（与 IncidentID 同时给时两条都要满足）
	IncidentIDs []string
	Source      string
	TargetKey   string
	// ReportIDs 来源是这几份调查报告之一
	ReportIDs []int64
	Statuses  []string
	// NotStatuses 状态不是这几种
	NotStatuses []string
	// AfterRollback 非空：改回去之后的结果是它
	AfterRollback string
	// ToVerify 只要待核实的
	ToVerify bool
	Limit    int
}

// ActionPlanLeftoverQuery 挂在别的事件上、因为同一对象另开了这一起（IncidentID）而没有自动改回的方案：
// 记过 Code 这一步、时刻在 Since 与 Until（零值 = 不限）之间，改的对象是 Subject 或原来那起事件的主体是 Subject
type ActionPlanLeftoverQuery struct {
	ClusterID  string
	IncidentID string
	Subject    string
	Code       string
	Since      time.Time
	Until      time.Time
	Limit      int
}

// ActionPlanStepQuery 按时间窗取方案步骤的条件（变更时间线用）；TargetKey 空 = 不限；时间窗左闭右开
type ActionPlanStepQuery struct {
	ClusterID string
	TargetKey string
	Statuses  []string
	Since     time.Time
	Until     time.Time
	Limit     int
}

// ActionPlanStepRow 一步，带上所属方案里时间线要的字段
type ActionPlanStepRow struct {
	ActionPlanStep
	TargetKey  string
	ChangeJSON string
	ApprovedBy string
}

// ActionPlanGuard 改状态时要同时成立的条件；零值 = 没有附加条件
type ActionPlanGuard struct {
	// ReportRole 非空：方案来源的报告（ReportID）仍是它那起事件最新的、角色为它的报告。报告已不在时不拦（说不上被取代）
	ReportRole string
	// Incident 非 nil：方案挂的事件仍是核对时的样子。事件已不在时不拦（由调用方按事件不在处理）
	Incident *ActionPlanIncident
	// PreviousVerified 同一集群同一对象没有待核实的方案（自动执行用；人批准不拦）
	PreviousVerified bool
}

// ActionPlanIncident 核对时事件的样子：没关闭、状态是 States 之一、复发次数没变
type ActionPlanIncident struct {
	ID         string
	States     []string
	Recurrence int
}

// ActionPlanRepository 方案
type ActionPlanRepository interface {
	// Create 新建方案并记下第一步，全部成功或全部不写
	Create(ctx context.Context, p *ActionPlan, first ActionPlanStep) error
	Get(ctx context.Context, id string) (*ActionPlan, error) // 没有时 (nil, nil)
	// CreateUnlessOpen 同 Create，另要写入的那一刻没有同一集群、同一来源、同一对象、状态在 open 里的方案（核对与写入是同一条 INSERT，
	// 并发建两次也只有一份）；已有时什么都不写，返回已有的那一份的编号，写成了为空串
	CreateUnlessOpen(ctx context.Context, p *ActionPlan, first ActionPlanStep, open []string) (existing string, err error)
	List(ctx context.Context, q ActionPlanQuery) ([]*ActionPlan, error)
	// Count 满足条件的有几份（不看 Limit）
	Count(ctx context.Context, q ActionPlanQuery) (int, error)
	// Leftovers 上一起事件留下的方案，新的在前
	Leftovers(ctx context.Context, q ActionPlanLeftoverQuery) ([]*ActionPlan, error)
	Steps(ctx context.Context, planID string) ([]ActionPlanStep, error)
	// Conclude 同 Transition，用于改成结束状态：它下发过的指令在历史里已有成败的，在同一个事务里按 rule 核对要不要补记
	// （判完到写下之间回执刚到；之后才到的由 CommandHistoryRepository.RecordResult 补）
	Conclude(ctx context.Context, p *ActionPlan, from string, step ActionPlanStep, rule PlanReceiptRule) (bool, error)
	// Transition 状态从 from 改成 p.Status（顺带写 p 的其它可变字段）并追加一步；当前状态不是 from 时返回 false（已被别人改过）
	Transition(ctx context.Context, p *ActionPlan, from string, step ActionPlanStep) (bool, error)
	// TransitionGuarded 同 Transition，另要 guard 里的条件在写入的那一刻仍成立（与改状态是同一条 UPDATE，核对与写入之间没有空档）：
	// 来源的报告已被取代时返回 ErrActionPlanReportSuperseded，事件不再是核对时的样子时返回 ErrActionPlanIncidentChanged，
	// 同一对象有待核实的方案时返回 ErrActionPlanPreviousUnverified，都什么都不写
	TransitionGuarded(ctx context.Context, p *ActionPlan, from string, step ActionPlanStep, guard ActionPlanGuard) (bool, error)
	// Withdraw 撤掉方案还没被 Agent 取走的指令 cmdID，并把方案从 from 改成 p.Status、追加一步（一个事务，全成或全不写）。
	// 指令在等待中的记为已撤回（写明 reason）；历史里还没有这条、或已确定没执行（超时、已撤回）的只改方案；已被取走的什么都不写
	Withdraw(ctx context.Context, p *ActionPlan, from string, step ActionPlanStep, cmdID, reason string) (PlanWithdrawal, error)
	// Verify 有人核实了：清掉方案 p 的待核实、追加一步，timeline 非 nil 时记进事件时间线（一个事务，全成或全不写）。
	// 要方案仍是 p 的状态与待核实原因；已被别人核实过、或状态变了时返回 false，什么都不写
	Verify(ctx context.Context, p *ActionPlan, step ActionPlanStep, timeline *AIOpsIncidentTimeline) (bool, error)
	// PlanByCommand 步骤里记过这条指令的方案；不是方案下发的为 (nil, nil)
	PlanByCommand(ctx context.Context, cmdID string) (*ActionPlan, error)
	// CountActive 同一集群同一对象处在 statuses 里的方案数
	CountActive(ctx context.Context, clusterID, targetKey string, statuses []string) (int, error)
	// DeleteDetachedBefore 删不挂在事件上、状态不在 keep 里、最后一次改状态早于 before 的方案（连同步骤，一个事务），返回删了几个。
	// 待核实的不删：删了就等于没人核实过却放开了
	DeleteDetachedBefore(ctx context.Context, before time.Time, keep []string) (int64, error)
	// StepsBetween 时间窗里处在 q.Statuses 的步骤（新的在前，最多 q.Limit 条）与满足条件的总数
	StepsBetween(ctx context.Context, q ActionPlanStepQuery) ([]ActionPlanStepRow, int64, error)
	// PlanCommandIDs 给定的指令编号里，哪些是方案的步骤下发的
	PlanCommandIDs(ctx context.Context, commandIDs []string) (map[string]bool, error)
}

// PlanReceipt 一份执行回执，连同它所属的方案现在的样子（同一个事务里读的）
type PlanReceipt struct {
	Plan      *ActionPlan
	Steps     []ActionPlanStep
	CommandID string
	Success   bool
	// Conflict 与同一条指令已存下的结果相反
	Conflict bool
}

// PlanReceiptNote 要补记什么；Step.Code 为空 = 不用补。时刻、方案号、指令号由写的一方填
type PlanReceiptNote struct {
	Step              ActionPlanStep
	NeedsVerification string                 // 非空 = 标待核实
	Timeline          *AIOpsIncidentTimeline // nil = 不挂在事件上
}

// PlanReceiptRule 这份回执要不要补记进方案（actions.NoteLateReceipt）；只看给它的东西，不读库
type PlanReceiptRule func(PlanReceipt) (PlanReceiptNote, error)

// PlanWithdrawal 撤回的结果（ActionPlanRepository.Withdraw）
type PlanWithdrawal int

const (
	// PlanWithdrawn 撤掉了：指令不会再交出去，方案已改
	PlanWithdrawn PlanWithdrawal = iota
	// PlanCommandTaken 指令已经被 Agent 取走，撤不掉，什么都没写
	PlanCommandTaken
	// PlanStateMoved 方案已不在 from（别处先改了），什么都没写
	PlanStateMoved
)

// ActionPlanDialect 方案的 SQL 方言
type ActionPlanDialect interface {
	Insert(p *ActionPlan) (query string, args []any)
	InsertStep(s ActionPlanStep) (query string, args []any)
	SelectByID(id string) (query string, args []any)
	// InsertUnlessOpen 同 Insert，另要没有同一集群、来源、对象、状态在 open 里的方案；SelectOpenSame 找那一份的编号（新的在前）
	InsertUnlessOpen(p *ActionPlan, open []string) (query string, args []any)
	SelectOpenSame(p *ActionPlan, open []string) (query string, args []any)
	List(q ActionPlanQuery) (query string, args []any)
	Count(q ActionPlanQuery) (query string, args []any)
	Leftovers(q ActionPlanLeftoverQuery) (query string, args []any)
	SelectSteps(planID string) (query string, args []any)
	UpdateFrom(p *ActionPlan, from string) (query string, args []any)
	// UpdateFromGuarded 同 UpdateFrom，另要 guard 的条件成立
	UpdateFromGuarded(p *ActionPlan, from string, guard ActionPlanGuard) (query string, args []any)
	// IncidentMoved 事件在、但已不是 want 的样子：一行一列的布尔
	IncidentMoved(want ActionPlanIncident) (query string, args []any)
	// NewerReport reportID 那份报告所在的事件里，有没有比它更新（次序见 AIReport.NewerThan）、角色为 role 的报告；
	// 存下时事件已变了样子的（Outdated）不算取代：一行一列的布尔
	NewerReport(reportID int64, role string) (query string, args []any)
	CountActive(clusterID, targetKey string, statuses []string) (query string, args []any)
	// DeleteDetachedBefore 依次执行的两条删除（先步骤、后方案），共用 args
	DeleteDetachedBefore(before time.Time, keep []string) (steps, plans string, args []any)
	// StepsBetween 取行与数总数的两条查询，共用 args（取行那条另在末尾加 limit）
	StepsBetween(q ActionPlanStepQuery) (rows, count string, args []any)
	SelectPlanCommandIDs(commandIDs []string) (query string, args []any)
	SelectByCommand(cmdID string) (query string, args []any)
	// MarkNeedsVerification 标待核实；已标过的不改原因
	MarkNeedsVerification(planID, reason string) (query string, args []any)
	// ClearNeedsVerification 清掉待核实；要方案仍是 p 的状态与原因
	ClearNeedsVerification(p *ActionPlan) (query string, args []any)
	// PreviousUnverified 同一集群同一对象有没有待核实的方案（不算 p 自己）：一行一列的布尔
	PreviousUnverified(p *ActionPlan) (query string, args []any)
	ScanStepRow(rows *sql.Rows) (ActionPlanStepRow, error)
	ScanPlan(row interface{ Scan(...any) error }) (*ActionPlan, error)
	ScanStep(rows *sql.Rows) (ActionPlanStep, error)
	// IsTargetBusy 该错误是否由「同一对象只能有一个进行中的方案」这条约束引起
	IsTargetBusy(err error) bool
}

// ErrActionPlanTargetBusy 迁到进行中时，同一对象已有另一个进行中的方案（并发批准时由数据库约束挡下）
var ErrActionPlanTargetBusy = errors.New("同一对象已有进行中的方案")

// ErrActionPlanReportSuperseded 方案来源的调查报告已被同一事件更新的报告取代（TransitionGuarded）
var ErrActionPlanReportSuperseded = errors.New("方案来源的调查报告已被更新的报告取代")

// ErrActionPlanPreviousUnverified 同一对象有待核实的方案（TransitionGuarded，只在 guard 要求时）
var ErrActionPlanPreviousUnverified = errors.New("同一对象上一次的执行结果还没核实")

// ErrActionPlanIncidentChanged 方案挂的事件已不是核对时的样子（刚关闭、进了恢复观察或又复发）（TransitionGuarded）
var ErrActionPlanIncidentChanged = errors.New("方案挂的事件已不是核对时的样子")
