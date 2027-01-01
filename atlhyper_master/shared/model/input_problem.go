package model

import "fmt"

// 输入不合格的原因代码（规格 FieldError.problem；页面按代码与参数写成各自的语言，通知设置与维护时段共用）
const (
	ProblemRequired        = "required"         // 没填
	ProblemOutOfRange      = "out_of_range"     // {min} {max}
	ProblemNotAllowed      = "not_allowed"      // 不在能选的里面
	ProblemDuplicate       = "duplicate"        // 列表里有重复的
	ProblemTooLong         = "too_long"         // {max} 个字
	ProblemTooMany         = "too_many"         // {max} 个
	ProblemControlChar     = "control_char"     // 有控制字符
	ProblemFormat          = "format"           // 写法不对
	ProblemNotAfterStart   = "not_after_start"  // 结束不晚于开始
	ProblemInThePast       = "in_the_past"      // 结束不晚于现在
	ProblemTooFar          = "period_too_long"  // {days} 天
	ProblemReceiverMissing = "receiver_missing" // 选的接收人已不在
	ProblemNotHTTPS        = "not_https"        // 地址要以 https:// 开头
	ProblemHasCredentials  = "has_credentials"  // 地址里带了账号密码
	ProblemNotForKind      = "not_for_kind"     // 这一种用不上的字段
	ProblemNameTaken       = "name_taken"       // 名称已有人用
	ProblemReceiverInUse   = "receiver_in_use"  // {rules} 引用它的规则名，{defaultPolicy} 默认策略也在用
	ProblemWebhookMissing  = "webhook_missing"  // 接收人没填 Webhook 地址
	ProblemToMissing       = "to_missing"       // 接收人没填收件人
	ProblemSMTPMissing     = "smtp_missing"     // 没填发件设置
	ProblemSecretAgain     = "secret_again"     // 地址换了，存着的密钥 / 密码不跟着过去，要重新填（SecretDestination）
	ProblemSendFailed      = "send_"            // 测试发送失败：后面接 channel.SendError*，{detail} 对方的原文
)

// InputProblem 输入里不合格的一项：哪个字段、哪种问题、参数。Kind 是它属于哪一类输入（errors.Is 用），
// Message 给直接调接口的人看
type InputProblem struct {
	Kind    error
	Field   string
	Problem string
	Params  map[string]any
	Message string
}

func (p *InputProblem) Error() string { return fmt.Sprintf("%v：%s", p.Kind, p.Message) }

// Unwrap 所属的那一类
func (p *InputProblem) Unwrap() error { return p.Kind }

// NewInputProblem 一项不合格；说明是「字段 + 问题」，params 为 nil = 没有参数
func NewInputProblem(kind error, field, problem string, params map[string]any, format string, args ...any) error {
	return &InputProblem{Kind: kind, Field: field, Problem: problem, Params: params, Message: fmt.Sprintf(format, args...)}
}
