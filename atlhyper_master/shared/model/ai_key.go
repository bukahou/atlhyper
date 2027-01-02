package model

import "errors"

// 改模型密钥的错误类别；具体哪一项不合格由 InputProblem 带着
var (
	ErrInvalidAIKey  = errors.New("模型密钥的设置不合规")
	ErrAIKeyNotFound = errors.New("模型密钥不存在")
	// ErrAIKeyInUse 还有模型在用，删不掉（InputProblem 带着是哪几个）
	ErrAIKeyInUse = errors.New("还有模型在用这把密钥")
	// ErrAIKeyChanged 看到的那一份之后刚被别人改过，这次没有改
	ErrAIKeyChanged = errors.New("这把密钥刚被改过")
)

// ProblemKeyInUse 还有模型在用这把密钥：{models} 是它们的名字
const ProblemKeyInUse = "key_in_use"

// ProblemKeyForAddress 用集群身份的厂商没填密钥，却自己填了接口地址（llm.KeylessAddressAllowed）
const ProblemKeyForAddress = "key_for_address"

// ProblemAddressRequired 这家没有默认的地址，接口地址必须填（llm.AddressMissing）
const ProblemAddressRequired = "address_required"

// AIKeyChange 改一把密钥：nil = 不改；APIKey 为空 = 不换（换了厂商或接口地址的去处时必须换）
type AIKeyChange struct {
	Name     *string
	Provider *string
	BaseURL  *string
	APIKey   string
}
