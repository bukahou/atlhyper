package handler

import (
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// ViewErrorCode 新接口出错时的原因（与规格里的 ViewErrorCode 枚举一致）；前端只按它显示原因
type ViewErrorCode string

const (
	CodeInvalidParams       ViewErrorCode = "invalid_params"
	CodeNotFound            ViewErrorCode = "not_found"
	CodeClusterOffline      ViewErrorCode = "cluster_offline"
	CodeUpstreamTimeout     ViewErrorCode = "upstream_timeout"
	CodeUpstreamUnavailable ViewErrorCode = "upstream_unavailable"
	CodeForbiddenField      ViewErrorCode = "forbidden_field"
	// CodeCodeNotReadable 这个服务的代码读不了（不知道仓库、仓库读不了、没连 GitHub）
	CodeCodeNotReadable ViewErrorCode = "code_not_readable"
	// CodeRevisionUnknown 不知道这个服务线上跑的是哪个提交，或给的提交不是它跑过的
	CodeRevisionUnknown ViewErrorCode = "revision_unknown"
	// CodeEnvironmentRequired 这个服务在几个环境里跑的代码不一样，没说要看哪一个
	CodeEnvironmentRequired ViewErrorCode = "environment_required"
	// CodeEnvironmentUnknown 见过这个服务，但没在给的这个环境里见过
	CodeEnvironmentUnknown ViewErrorCode = "environment_unknown"
	// CodeFileTooLarge 有这个文件，但太大没有读
	CodeFileTooLarge ViewErrorCode = "file_too_large"
	// CodeCodeHostLimited GitHub 限流中，或这一次调 GitHub 的次数用完了
	CodeCodeHostLimited ViewErrorCode = "code_host_limited"
	// CodeHistoryUnavailable 会改集群的操作写不进指令历史：为了留痕没有下发，集群没有改动
	CodeHistoryUnavailable ViewErrorCode = "history_unavailable"
	// CodePlanState 方案当前的状态不允许这样做（如已经批准过）
	CodePlanState ViewErrorCode = "plan_state"
	// CodeOwnerChanged 认领 / 转交 / 放手时，提交的人看到的处理人已经过时（期间有人认领、转交、接手或放手）：刷新后再操作
	CodeOwnerChanged ViewErrorCode = "owner_changed"
	// CodeNewUsualChanged 认作新的平时、撤回时，事件已经不是提交的人看到的样子（已经结束、多了一项、出了别的问题、早就不算数了）：刷新后再看
	CodeNewUsualChanged ViewErrorCode = "new_usual_changed"
	// CodePlanExpired 方案已作废：挂的事件已关闭，或不挂事件的方案过了批准期限
	CodePlanExpired ViewErrorCode = "plan_expired"
	// CodePlanSuperseded 批准时方案来源的调查已被更新的调查取代：方案已作废，没有执行
	CodePlanSuperseded ViewErrorCode = "plan_superseded"
	// CodePlanIncidentRecovered 批准的那一刻方案挂的事件刚恢复：没有执行，方案留在待批准
	CodePlanIncidentRecovered ViewErrorCode = "plan_incident_recovered"
	// CodePlanIncidentChanged 批准的那一刻方案挂的事件刚又复发（状态变了）：没有执行，方案留在待批准
	CodePlanIncidentChanged ViewErrorCode = "plan_incident_changed"
	// CodePlanCommandTaken 要撤回时指令已被 Agent 取走：撤不掉，照常执行与观察
	CodePlanCommandTaken ViewErrorCode = "plan_command_taken"
	// CodePlanNotToVerify 要核实的方案现在不用核实：没有待核实、还没结束，或刚被别人核实过
	CodePlanNotToVerify ViewErrorCode = "plan_not_to_verify"
	// CodeTargetBusy 同一个对象上已经有方案在执行或观察
	CodeTargetBusy ViewErrorCode = "target_busy"
	// CodeArgoManaged 对象归 Argo CD 管且开了自动同步或自动纠偏，改动要去 git 里改
	CodeArgoManaged ViewErrorCode = "argo_managed"
	// CodeHPAManaged 调副本数而对象归 HPA 管：调的数会被 HPA 改回，要改 HPA 的最少 / 最多副本数
	CodeHPAManaged ViewErrorCode = "hpa_managed"
	// CodeOwnWorkload 要换镜像、改副本数的是 AtlHyper 自己的工作负载：去部署清单里改，没有执行
	CodeOwnWorkload ViewErrorCode = "own_workload"
	// CodeTargetMissing 批准时集群最新快照里找不到改动的对象或容器：没有执行，方案留在待批准
	CodeTargetMissing ViewErrorCode = "target_missing"
	// CodeTargetReplaced 批准时改的对象已被删掉、又建了同名的（不是方案当初看的那一个）：没有执行，方案留在待批准
	CodeTargetReplaced ViewErrorCode = "target_replaced"
	// CodeSuggestionStale 按容量建议生成方案时，建议是按旧的情况算的（缓存已失效，或对象的原值、Pod 数已变）：没有生成，等下一次计算
	CodeSuggestionStale ViewErrorCode = "suggestion_stale"
	// CodeLowerUnproven 按容量建议生成方案时，调低申请只有估算（证明不了实际用量中间一直有读数）：没有生成
	CodeLowerUnproven ViewErrorCode = "lower_unproven"
	// CodePlanResultPending 批准后指令没能下发（集群没有改动），记成失败时暂时写不进库：方案先显示执行中，恢复后补记成没下发
	CodePlanResultPending ViewErrorCode = "plan_result_pending"
	// CodePostmortemState 事件还没恢复，或复盘已确认
	CodePostmortemState ViewErrorCode = "postmortem_state"
	// CodePostmortemEdited 现在的稿有人写过或改过，重新起草要先确认
	CodePostmortemEdited ViewErrorCode = "postmortem_edited"
	// CodeDrafting 这起事件的复盘正在起草
	CodeDrafting ViewErrorCode = "drafting"
	// CodeInternal 服务端出错（原因只进日志）
	CodeInternal ViewErrorCode = "internal"
	// CodeNoSnapshot 集群还没上报快照（Agent 刚接入或一直没连上）
	CodeNoSnapshot ViewErrorCode = "no_snapshot"
	// CodeNotCollected 对象不在快照里，而这一类这一轮没采到（沿用的上一轮里也没有，或已留空）：不能说对象不在了
	CodeNotCollected ViewErrorCode = "not_collected"
	// CodeBadCredentials 账号或密码不对（已登录的人再交一次密码时：密码不对）
	CodeBadCredentials ViewErrorCode = "bad_credentials"
	// CodeAccountLocked 这个账号连续输错，暂时锁住了；CodeSourceLocked 从这个地址来的错得太多，这个地址暂时都登不了
	CodeAccountLocked ViewErrorCode = "account_locked"
	CodeSourceLocked  ViewErrorCode = "source_locked"
	// CodeAccountDisabled 账号已停用
	CodeAccountDisabled ViewErrorCode = "account_disabled"
	// CodeSetupCodeInvalid 登录名或设定码不对，或码已过期、已用过
	CodeSetupCodeInvalid ViewErrorCode = "setup_code_invalid"
	// CodeMailCodeInvalid 寄到邮箱的验证码不对、已过期、已用过，或这个邮箱现在不能这样设密码（分不出是哪一种）
	CodeMailCodeInvalid ViewErrorCode = "mail_code_invalid"
	// CodeMailNotConfigured 没有配发信，寄不了验证码
	CodeMailNotConfigured ViewErrorCode = "mail_not_configured"
	// CodePasswordProofChanged 本人改密码，现在该凭的是另一样（验证码、现在的密码）：重读 /auth/me
	CodePasswordProofChanged ViewErrorCode = "password_proof_changed"
	// CodeMailServerDeployed 发件设置由部署配置给（MASTER_SMTP_*），在本系统里改不了
	CodeMailServerDeployed ViewErrorCode = "mail_server_deployed"
	// CodeEmailAlreadySet 自己的账号上已经有邮箱了，要换得找管理员
	CodeEmailAlreadySet ViewErrorCode = "email_already_set"
	// CodeReauthRequired 做这件事要先确认是本人（回答里写着怎么确认，见 ReauthFailure）；⛔ 不是登录失效
	CodeReauthRequired ViewErrorCode = "reauth_required"
	// CodeMemberProtected 不许对这个成员这样做（是自己、是管理员、用外部账号登录的、已经注册过的）
	CodeMemberProtected ViewErrorCode = "member_protected"
	// CodeLastAdmin 另外没有进得来的管理员了（还没注册的不算）：不能删除、停用、降级
	CodeLastAdmin ViewErrorCode = "last_admin"
	// CodeEmailTaken 名单里已经有别人用这个邮箱
	CodeEmailTaken ViewErrorCode = "email_taken"
	// CodeUsernameTaken 账号已被占用
	CodeUsernameTaken ViewErrorCode = "username_taken"
	// CodeSetupCodesKept 他手里没用掉的设定码没作废成（改成管理员、停用、重新启用时）：再做一次
	CodeSetupCodesKept ViewErrorCode = "setup_codes_kept"
	// CodeSessionsKept 以前的网页登录没退出成，可能还能用：再做一次
	CodeSessionsKept ViewErrorCode = "sessions_kept"
	// CodeProgramsKept 他连着的外部程序没断干净，这件事停在了半路：再做一次
	CodeProgramsKept ViewErrorCode = "programs_kept"
	// CodeConnectExpired 外部程序的这次连接过期了（发起之后 10 分钟），或地址不对：回到程序里重新连接
	CodeConnectExpired ViewErrorCode = "connect_expired"
	// CodeConnectPromptChanged 在允许页上停了超过 5 分钟，或内容变了；CodeConnectAccountChanged 这期间换了账号：都要重新看一遍
	CodeConnectPromptChanged  ViewErrorCode = "connect_prompt_changed"
	CodeConnectAccountChanged ViewErrorCode = "connect_account_changed"
	// CodeConnectInvalid 程序发来的请求不对，或不信任它；CodeConnectProgramUnavailable 读不到它的说明文件
	CodeConnectInvalid            ViewErrorCode = "connect_invalid"
	CodeConnectProgramUnavailable ViewErrorCode = "connect_program_unavailable"
	// CodeRateLimited 同一件事刚做过、还没到下一次（如接入体检的立刻重查，同一服务 1 分钟一次），
	// 或请求太多（同一调用者调会发 Agent 指令的接口太频繁、集群排着的查询满了）；响应头 Retry-After 给秒数
	CodeRateLimited ViewErrorCode = "rate_limited"
	// CodeAnalysisNotConfigured 深度分析还没有分配模型（改档位要先分配）
	CodeAnalysisNotConfigured ViewErrorCode = "analysis_not_configured"
	// CodeLoginRequired 没登录；CodeSessionExpired 登录已失效（过期、退出、作废、停用）：认证中间件与刷新接口用，取值定义在中间件
	CodeLoginRequired  ViewErrorCode = middleware.CodeLoginRequired
	CodeSessionExpired ViewErrorCode = middleware.CodeSessionExpired
	// CodeSessionReplaced 续期用的那张刷新令牌属于刚换掉的登录（同一个浏览器里又确认了一次身份）：
	// 新的 Cookie 已经给出，页面稍等再续一次
	CodeSessionReplaced ViewErrorCode = "session_replaced"
	// CodeCannotUpdate 外面的机器上的程序现在不能从网页更新：已经是新的、没有在送数据、已经在换，或这个集群里没有能换的
	CodeCannotUpdate ViewErrorCode = "cannot_update"
)

// ViewError 出错响应：{"error": "…", "code": "…"}
type ViewError struct {
	Error string        `json:"error"`
	Code  ViewErrorCode `json:"code"`
}

// FieldError 表单某一项不合格（规格 FieldError）：界面把提示标在 field 那一项上
type FieldError struct {
	Error string        `json:"error"`
	Code  ViewErrorCode `json:"code"`
	Field string        `json:"field"` // 请求里不合格的那个字段名
	// Problem 不合格的原因代码（如 too_short），Params 它的参数（如 {"min": 12}）：页面照着说，规则只在后端；没细分时不给
	Problem string         `json:"problem,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
}

// WriteFieldError 某一项不合格：400 + invalid_params + 字段名
func WriteFieldError(w http.ResponseWriter, field, message string) {
	WriteJSON(w, http.StatusBadRequest, FieldError{Error: message, Code: CodeInvalidParams, Field: field})
}

// WriteFieldProblem 某一项不合格，并给出原因代码与参数
func WriteFieldProblem(w http.ResponseWriter, field, problem string, params map[string]any, message string) {
	WriteJSON(w, http.StatusBadRequest, FieldError{Error: message, Code: CodeInvalidParams, Field: field, Problem: problem, Params: params})
}

// WriteInputProblem 输入里不合格的一项（400，或与已有的冲突时 409）：字段、原因代码与参数，页面照着写成话
func WriteInputProblem(w http.ResponseWriter, status int, p *model.InputProblem) {
	WriteJSON(w, status, FieldError{Error: p.Error(), Code: CodeInvalidParams, Field: p.Field, Problem: p.Problem, Params: p.Params})
}

// WriteViewError 写带原因代码的出错响应
func WriteViewError(w http.ResponseWriter, status int, code ViewErrorCode, message string) {
	WriteJSON(w, status, ViewError{Error: message, Code: code})
}

// StepFailure 主控拼数据的这一步算不算没做成（交给 telemetry.Step 的 done）：集群还没上报、数据还没有（notYet）不算
func StepFailure(err, notYet error) error {
	if errors.Is(err, notYet) {
		return nil
	}
	return err
}

// WriteServicesError 存储还没就绪、这几份没查到时 404 no_snapshot（不是「没有服务」，也不是「没有这个服务」），其余 500
func WriteServicesError(w http.ResponseWriter, err error, msg string) {
	if errors.Is(err, model.ErrSnapshotNotReady) {
		WriteViewError(w, http.StatusNotFound, CodeNoSnapshot, "数据尚未就绪")
		return
	}
	writeError(w, http.StatusInternalServerError, msg)
}
