// atlhyper_master_v2/database/errors.go
// 数据库层错误定义
package database

import "errors"

var (
	// ErrIdentityExists 外部身份（issuer + subject）已关联到某个用户
	ErrIdentityExists = errors.New("外部身份已存在")
	// ErrUsernameTaken 用户名已被占用
	ErrUsernameTaken = errors.New("用户名已被占用")
	// ErrClusterExists 集群 ID 已登记
	ErrClusterExists = errors.New("集群已登记")
	// ErrClusterNotFound 集群未登记
	ErrClusterNotFound = errors.New("集群未登记")

	// ErrServiceAccountNotFound 服务账号不存在（或该 id 不是服务账号）
	ErrServiceAccountNotFound = errors.New("服务账号不存在")
	// ErrAPITokenNotFound 该账号下没有这枚访问令牌
	ErrAPITokenNotFound = errors.New("访问令牌不存在")
	// ErrAPITokenLimitReached 该账号未吊销的访问令牌已达上限
	ErrAPITokenLimitReached = errors.New("访问令牌数已达上限")

	// ErrNotifyReceiverNameTaken 接收人名称已被占用
	ErrNotifyReceiverNameTaken = errors.New("接收人名称已存在")
	// ErrNotifyReceiverNotFound 接收人不存在
	ErrNotifyReceiverNotFound = errors.New("接收人不存在")
	// ErrAIRoleBudgetMissing 这个 AI 用途还没有设置（没分配模型）
	ErrAIRoleBudgetMissing = errors.New("这个 AI 用途还没有设置")
	// ErrNotifyRuleNotFound 路由规则不存在
	ErrNotifyRuleNotFound = errors.New("路由规则不存在")
	// ErrNotifyRuleOrderMismatch 重排给出的 id 不是全部规则的一个排列
	ErrNotifyRuleOrderMismatch = errors.New("规则顺序必须恰好包含全部规则各一次")
	// ErrNotifySilenceNotFound 静默不存在
	ErrNotifySilenceNotFound = errors.New("静默不存在")
	// ErrNotifyEncryptionUnavailable 没有配置加密密钥，接收人的凭据无法落库（宁可拒绝，也不存明文）
	ErrNotifyEncryptionUnavailable = errors.New("未配置加密密钥，无法保存接收人配置")
	// ErrEncryptionUnavailable 没有加密器，敏感字段（如模型服务的 API Key）无法落库
	ErrEncryptionUnavailable = errors.New("未配置加密密钥，无法保存敏感字段")

	// ErrRecurrenceNotApplied 复发没有写：事件不存在或已关闭（迟到的复发不重开已关闭的事件）
	ErrRecurrenceNotApplied = errors.New("复发没有写：事件不存在或已关闭")
	// ErrRecurrenceTimelineNotWritten 复发的时间线那一条没有写进去（影响 0 行）
	ErrRecurrenceTimelineNotWritten = errors.New("复发的时间线没有写进去")
	// ErrRecurrenceAlreadyRecorded 这次复发已经写过：同一起事件在同一时刻已有一条复发时间线（重投、重放时不再加一次）
	ErrRecurrenceAlreadyRecorded = errors.New("这次复发已经写过")
)
