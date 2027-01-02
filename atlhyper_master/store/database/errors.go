// 数据库层错误定义
package database

import (
	"errors"
	"fmt"
)

var (
	// ErrNotWritable 库写不进：文件或目录归别的用户，或被设成了只读
	ErrNotWritable = errors.New("库写不进")

	// ErrEncryptionKeyMismatch 配置的凭据加密密钥与库不匹配（库里的校验值或已有的加密凭据用哪把都解不开）
	ErrEncryptionKeyMismatch = errors.New("加密密钥与库不匹配")

	// ErrIdentityExists 外部身份（issuer + subject）已关联到某个用户
	ErrIdentityExists = errors.New("外部身份已存在")
	// ErrInternalIDTaken 第三方账号的稳定键已属于别的账号
	ErrInternalIDTaken = errors.New("稳定键已被占用")
	// ErrUsernameTaken 用户名已被占用
	ErrUsernameTaken = errors.New("用户名已被占用")
	// ErrNameTaken 别的账号的账号名或名字就是它
	ErrNameTaken = errors.New("已经有人叫这个名字")
	// ErrEmailTaken 名单里已经有人用这个邮箱
	ErrEmailTaken = errors.New("邮箱已被占用")
	// ErrMemberIsAdmin 他是管理员：换邮箱、让他重新注册要先把他降级
	ErrMemberIsAdmin = errors.New("他是管理员")
	// ErrUserNotFound 没有这个人的账号（或该 id 是服务账号）
	ErrUserNotFound = errors.New("用户不存在")
	// ErrLastActiveAdmin 另外没有进得来的管理员了（还没设过密码的不算）：不能降级、停用、删除
	ErrLastActiveAdmin = errors.New("另外没有进得来的管理员了")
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
	// ErrAIKeyGone 模型要用的那把密钥已经没有了（看过之后刚被删掉）
	ErrAIKeyGone = errors.New("模型要用的密钥已经没有了")
	// ErrAIRoleBudgetMissing 这个 AI 用途还没有设置（没分配模型）
	ErrAIRoleBudgetMissing = errors.New("这个 AI 用途还没有设置")
	// ErrNotifyRuleNotFound 路由规则不存在
	ErrNotifyRuleNotFound = errors.New("路由规则不存在")
	// ErrNotifyRuleOrderMismatch 重排给出的 id 不是全部规则的一个排列
	ErrNotifyRuleOrderMismatch = errors.New("规则顺序必须恰好包含全部规则各一次")
	// ErrNotifySilenceNotFound 静默不存在
	ErrNotifySilenceNotFound = errors.New("静默不存在")
	// ErrNotifySMTPDeployed 发件设置由部署配置给（MASTER_SMTP_*），不在库里改
	ErrNotifySMTPDeployed = errors.New("发件设置由部署配置给（MASTER_SMTP_*），要到那里改")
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

// ErrSchemaNewerThanCode 库的表结构版本比这版代码认得的最新迁移新：库被更新的版本升级过，又换回了旧版本。
// 迁移只往上走，旧代码照常起来会按旧的表结构写新表（写失败或写错），所以启动失败
var ErrSchemaNewerThanCode = errors.New("库的表结构比这版代码新")

// SchemaNewerThanCodeError 库比代码新时的启动错误，带两边的版本（errors.Is 认 ErrSchemaNewerThanCode）
type SchemaNewerThanCodeError struct {
	Database        string // 哪个库（主库 / 复发日志库）
	DatabaseVersion int64  // 库里已执行到的迁移编号
	CodeVersion     int64  // 这版代码认得的最新迁移编号
}

func (e *SchemaNewerThanCodeError) Error() string {
	return fmt.Sprintf("%s的表结构版本 %d 比这版代码认得的最新版本 %d 新（库被更新的版本升级过）：回退镜像要先换回升级前的库，再启动这一版",
		e.Database, e.DatabaseVersion, e.CodeVersion)
}

func (e *SchemaNewerThanCodeError) Unwrap() error { return ErrSchemaNewerThanCode }
