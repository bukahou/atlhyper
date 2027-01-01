package middleware

import (
	"context"
	"encoding/json"
	"sync"
)

// auditNote 处理函数在执行过程中补给审计的信息（目前只有下发的指令编号）。
// 审计中间件在调用处理函数前放进请求上下文，处理函数返回后读出写进记录。
type auditNote struct {
	mu        sync.Mutex
	commandID string
	subject   *auditSubject    // 登录类请求：主体是访客，成功登录的人由处理函数交过来
	outcome   *bool            // 结果不能从状态码看出时（外部身份回调一律 302），由处理函数说
	target    *auditTargetNote // 对象在请求体里时，由处理函数交过来
	clusterID string           // 改的是哪个集群的设置（变更时间线按集群列设置的修改）
	keep      bool             // 按需审计的路由：处理函数说要记才记（见 KeepAuditRecord）
	planGaps  string           // 批准方案那一刻缺的几项（JSON；空串 = 没记）
	reason    string           // 没做成的原因代码（空 = 按状态码写）
	action    string           // 做的其实是另一件事：改写路由登记的动作与对象（空 = 照登记的）
	resource  string
	detail    string // 记进「请求内容」的（JSON；空 = 照请求体）
}

type auditTargetNote struct {
	namespace string
	name      string
}

type auditSubject struct {
	userID   int64
	username string
	role     int
}

type auditNoteKey struct{}

func withAuditNote(ctx context.Context) (context.Context, *auditNote) {
	note := &auditNote{}
	return context.WithValue(ctx, auditNoteKey{}, note), note
}

// RecordCommandID 把这次请求下发的指令编号记进审计。
// 请求没有经过审计中间件时什么也不做，处理函数不必关心自己有没有被审计。
func RecordCommandID(ctx context.Context, commandID string) {
	note, ok := ctx.Value(auditNoteKey{}).(*auditNote)
	if !ok {
		return
	}
	note.mu.Lock()
	note.commandID = commandID
	note.mu.Unlock()
}

func (n *auditNote) CommandID() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.commandID
}

// RecordAuditSubject 把这次请求「是谁」交给审计（登录类请求用：请求本身的主体是访客）。没经过审计中间件时什么也不做
func RecordAuditSubject(ctx context.Context, userID int64, username string, role int) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.subject = &auditSubject{userID: userID, username: username, role: role}
		note.mu.Unlock()
	}
}

// RecordAuditOutcome 把这次请求成没成功交给审计（结果不能从状态码看出时用）。没经过审计中间件时什么也不做
func RecordAuditOutcome(ctx context.Context, success bool) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.outcome = &success
		note.mu.Unlock()
	}
}

func (n *auditNote) snapshot() (subject *auditSubject, outcome *bool, target *auditTargetNote, clusterID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.subject, n.outcome, n.target, n.clusterID
}

// RecordAuditCluster 把这次改的是哪个集群的设置交给审计（集群在请求体或对象里、路径上没有时用）。没经过审计中间件时什么也不做
func RecordAuditCluster(ctx context.Context, clusterID string) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.clusterID = clusterID
		note.mu.Unlock()
	}
}

// RecordAuditTarget 把这次操作的对象交给审计（对象在请求体里、路径上没有时用；类型取路由登记的 resource）。
// 没经过审计中间件时什么也不做
func RecordAuditTarget(ctx context.Context, namespace, name string) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.target = &auditTargetNote{namespace: namespace, name: name}
		note.mu.Unlock()
	}
}

// RecordAuditReason 没做成的原因代码（如 account_locked）交给审计：状态码分不清「密码不对」与「锁住了」。没经过审计中间件时什么也不做
func RecordAuditReason(ctx context.Context, code string) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.reason = code
		note.mu.Unlock()
	}
}

// RecordAuditDetail 「请求内容」记这几样，不照请求体：请求里看不出改之前是什么、带着凭据没有记请求体时用。
// ⛔ 不放凭据。没经过审计中间件时什么也不做
func RecordAuditDetail(ctx context.Context, detail any) {
	note, ok := ctx.Value(auditNoteKey{}).(*auditNote)
	if !ok {
		return
	}
	text, err := json.Marshal(detail)
	if err != nil {
		auditLog.Error("审计的内容编不成 JSON", "err", err)
		return
	}
	note.mu.Lock()
	note.detail = string(text)
	note.mu.Unlock()
}

func (n *auditNote) detailJSON() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.detail
}

// RecordAuditAs 这次做的不是路由登记的那件事，审计照这个动作与对象写（外部登录的回调：第一次来的人是提交申请，不是登录）。
// 名字要在规格的枚举里。没经过审计中间件时什么也不做
func RecordAuditAs(ctx context.Context, action, resource string) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.action, note.resource = action, resource
		note.mu.Unlock()
	}
}

// named 记成哪个动作、哪种对象
func (n *auditNote) named(config AuditConfig) (action, resource string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.action == "" {
		return config.Action, config.Resource
	}
	return n.action, n.resource
}

func (n *auditNote) failureReason() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.reason
}

// KeepAuditRecord 按需审计的路由（AuditConfig.OnDemand）这一次要记一条。
// 如刷新登录：每次续期不记，认出刷新令牌被重复使用时才记。没经过审计中间件时什么也不做
func KeepAuditRecord(ctx context.Context) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.keep = true
		note.mu.Unlock()
	}
}

func (n *auditNote) kept() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.keep
}

// RecordAuditPlanGaps 批准方案那一刻缺的几项（自动执行要的几项，JSON 数组）交给审计。没经过审计中间件时什么也不做
func RecordAuditPlanGaps(ctx context.Context, gapsJSON string) {
	if note, ok := ctx.Value(auditNoteKey{}).(*auditNote); ok {
		note.mu.Lock()
		note.planGaps = gapsJSON
		note.mu.Unlock()
	}
}

func (n *auditNote) planGapsJSON() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.planGaps
}
