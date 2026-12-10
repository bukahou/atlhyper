package model

// ConditionTargetView 告警条件开的事件：条件盯的是什么。事件详情、深度分析与复盘的上下文、AI 的事件工具都用这一份。
// 条件看的指标落到服务上（为了把事件挂到工作负载上），但它盯的对象（尤其是一种错误的指纹）要原样带出来：调查按它去查
type ConditionTargetView struct {
	// Kind service / pod / node / host / error_group / pvc（ConditionTarget*）；条件已删除或没读到时为空串
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	// Name 对象的名字；error_group 时是错误的指纹
	Name string `json:"name"`
	// Deleted 开这起事件的条件已经删除，盯的是什么已无从得知
	Deleted bool `json:"deleted"`
	// Unavailable 这一次没读到条件（读库失败）：不知道，⛔ 不当成没有
	Unavailable bool `json:"unavailable"`
	// ErrorGroup 盯的是一种错误时：库里记着的那一种；不是错误、或库里已没有这一种（过了保留期）时为 null
	ErrorGroup *ConditionTargetError `json:"errorGroup"`
}

// ConditionTargetErrorGroup 条件盯的那一种错误
type ConditionTargetError struct {
	Fingerprint string `json:"fingerprint"`
	Service     string `json:"service"`
	Namespace   string `json:"namespace"`
	Type        string `json:"type"` // 错误类型；没有异常事件时为空串
	// Operation 出错的操作；调用别人出的错，被调的路径是内容级（ErrorCallView）：没有 traces.read 时为空串、OperationHidden 为 true
	Operation       string `json:"operation"`
	Call            bool   `json:"call"`
	OperationHidden bool   `json:"operationHidden"`
	// Method 出错那一段的 HTTP 方法；Peer 调的是谁（内容级：没有 traces.read 时为空串、PeerHidden 为 true）
	Method     string `json:"method"`
	Peer       string `json:"peer"`
	PeerHidden bool   `json:"peerHidden"`
	// StatusCode 最近一次记到的最常见的 HTTP 状态码；没有为 0
	StatusCode int `json:"statusCode"`
	// Regrouped 这一种是按旧分法记的、分法变了以后没再出现：按它查次数与样例会查不到
	Regrouped bool `json:"regrouped"`
}

// TargetErrorOf 一种错误的名目 → 条件盯的那一种（内容完整；给谁看由 ForReader 裁）；nil 原样返回
func TargetErrorOf(brief *ErrorGroupBrief) *ConditionTargetError {
	if brief == nil {
		return nil
	}
	return &ConditionTargetError{Fingerprint: brief.Fingerprint, Service: brief.Service, Namespace: brief.Namespace,
		Type: brief.Type, Operation: brief.Operation, Call: brief.Call, Method: brief.Method, Peer: brief.Peer,
		StatusCode: brief.StatusCode, Regrouped: brief.Regrouped}
}

// ForReader 给某个读者看的一份：调用别人出的错，被调的路径与对端按 ErrorCallView 的规则裁（与错误页、⌘K 搜索同一处规则）；nil 原样返回
func (g *ConditionTargetError) ForReader(canReadContent bool) *ConditionTargetError {
	if g == nil {
		return nil
	}
	cp := *g
	cp.Operation, cp.Peer, cp.OperationHidden, cp.PeerHidden = ErrorCallView(g.Call, canReadContent, g.Operation, g.Peer)
	return &cp
}

// ConditionTargetOfError 由一种错误的名目拼出条件盯的对象（内容完整；给谁看由 ForReader 裁）
func ConditionTargetOfError(fingerprint string, brief *ErrorGroupBrief) *ConditionTargetView {
	return &ConditionTargetView{Kind: ConditionTargetErrorGroup, Name: fingerprint, ErrorGroup: TargetErrorOf(brief)}
}

// ForReader 给某个读者看的一份：调用别人出的错，被调的路径按 ErrorCallView 的规则裁（与错误页、⌘K 搜索同一处规则）；nil 原样返回
func (v *ConditionTargetView) ForReader(canReadContent bool) *ConditionTargetView {
	if v == nil {
		return nil
	}
	out := *v
	out.ErrorGroup = v.ErrorGroup.ForReader(canReadContent)
	return &out
}
