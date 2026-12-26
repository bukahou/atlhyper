// request_breakdown.go 一个服务（或它的一个接口）收到的请求从哪来：按调用方、来源、接口数个数。
package apm

// 请求从哪来按哪几样分（RequestBreakdownField.Field）；其余是约定的属性名（client.address、http.response.status_code、k8s.pod.name）
const (
	BreakdownOperation = "operation"  // 接口（操作名，见 OperationOf）
	BreakdownClient    = "user_agent" // 调用方报的程序名（User-Agent 的第一段；浏览器按系统归类）
)

const (
	// BreakdownTopValues 每一样最多列几个取值
	BreakdownTopValues = 6
	// BreakdownCallerSample 认上一段是谁时最多看最近多少个请求
	BreakdownCallerSample = 2000
)

// RequestBreakdown 一段时间里收到的请求从哪来
type RequestBreakdown struct {
	Requests int64 `json:"requests"` // 这段时间的全部请求（服务端的段）
	Errors   int64 `json:"errors"`
	// NoParent 没有上一段的：从集群外直接来的，或调用方没有接链路
	NoParent int64                   `json:"noParent"`
	Fields   []RequestBreakdownField `json:"fields"`
	// Callers 上一段是哪个服务，按最近 CallersOf 个有上一段的请求数；Name 为空 = 有上一段、但它不在链路数据里
	Callers   []RequestCaller `json:"callers"`
	CallersOf int64           `json:"callersOf"`
}

// RequestBreakdownField 按一样分：次数多的在前，最多 BreakdownTopValues 个（其余的次数 = Requests 减去列出来的）
type RequestBreakdownField struct {
	Field  string                  `json:"field"`
	Values []RequestBreakdownValue `json:"values"`
}

// RequestBreakdownValue 一个取值；Value 为空 = 请求上没有这一样
type RequestBreakdownValue struct {
	Value    string  `json:"value"`
	Requests int64   `json:"requests"`
	Errors   int64   `json:"errors"`
	P95Ms    float64 `json:"p95Ms"`
	MaxMs    float64 `json:"maxMs"`
}

// RequestCaller 上一段所属的服务
type RequestCaller struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Requests  int64  `json:"requests"`
	Errors    int64  `json:"errors"`
}
