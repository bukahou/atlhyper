package command

// Problem 写动作参数里不合格的一处。
//
// Validate 只返回第一处的 Err（英文，下发前与 Agent 执行前用，说法不变）；
// 要一次列全、换一种语言说的调用方用各参数的 Problems，按 Code 写话（⛔ 不比对 Err 的文字）。
// 同一份参数每次列出的顺序相同，Validate 因此每次返回同一处。
type Problem struct {
	Field string // 参数里的位置：container、image、replicas、requests.memory、limits.cpu、namespace、name；整份参数的问题为空串
	Code  string // Problem* 之一
	Key   string // requests / limits 里的资源项（cpu、memory）；别的为空串
	Value string // 交上来的值（原样；缺的为空串）
	Err   error  // 这一处的英文说明
}

// 参数不合格的类别
const (
	ProblemRequired          = "required"            // 缺
	ProblemInvalidName       = "invalid_name"        // 名字不合 K8s 的命名规则
	ProblemInvalidImage      = "invalid_image"       // 镜像引用解析不了
	ProblemOutOfRange        = "out_of_range"        // 副本数超出范围
	ProblemNothingToChange   = "nothing_to_change"   // requests、limits 都没写
	ProblemUnknownResource   = "unknown_resource"    // 只能改 cpu、memory
	ProblemInvalidQuantity   = "invalid_quantity"    // 不是 K8s 的数量写法
	ProblemNotPositive       = "not_positive"        // 数量要大于 0
	ProblemLimitBelowRequest = "limit_below_request" // 同一项的上限低于申请
)

// ProblemCodes 全部类别（换说法的调用方据此核对每一类都有话）
var ProblemCodes = []string{ProblemRequired, ProblemInvalidName, ProblemInvalidImage, ProblemOutOfRange, ProblemNothingToChange,
	ProblemUnknownResource, ProblemInvalidQuantity, ProblemNotPositive, ProblemLimitBelowRequest}

// firstErr 第一处的说明；没有问题为 nil
func firstErr(problems []Problem) error {
	if len(problems) == 0 {
		return nil
	}
	return problems[0].Err
}
