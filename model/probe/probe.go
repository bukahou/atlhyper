// Package probe 外部探测（从外面访问对外入口）在 Agent 与 Master 之间共用的形状：
// 探测配置（Master 存、Agent 拉）与 query_probes 指令的返回（Agent 从 ClickHouse 取原始聚合，判断在 Master）。
package probe

import (
	"errors"
	"fmt"
	"strings"
)

// 期望的响应：只认 2xx，或 2xx 与 3xx 都算打得开
const (
	Expect2xx    = "2xx"
	Expect2xx3xx = "2xx_3xx"
	// ExpectAnswered 只用来查询，不能配置：4xx 也不算没打开（没人配过检查地址、从来没打开成功过的入口，见 Master 的 probes）
	ExpectAnswered = "2xx_3xx_4xx"
)

// SucceededClasses 按期望算打得开的状态码类别（http.status_class 的取值）；没给期望按默认。
// 主控按格算失败次数与 Agent 查「最近一次没打开」用这同一份
func SucceededClasses(expect string) []string {
	switch expect {
	case Expect2xx:
		return []string{"2xx"}
	case ExpectAnswered:
		return []string{"2xx", "3xx", "4xx"}
	}
	return []string{"2xx", "3xx"}
}

// Succeeded 按期望判一次结果算不算打得开：没收到回应一律不算
func Succeeded(statusCode int, errType, expect string) bool {
	if errType != "" || statusCode == 0 {
		return false
	}
	if expect == Expect2xx {
		return statusCode >= 200 && statusCode < 300
	}
	return statusCode >= 200 && statusCode < 400
}

// 配置的默认值与取值范围（Master 校验、Agent 兜底，同一份）
const (
	DefaultPath = "/"
	// DefaultExpect 首页跳到登录页、跳到带语言的路径都是正常的回应，默认算打得开；4xx 不算（路由丢了多半是 404）
	DefaultExpect   = Expect2xx3xx
	DefaultInterval = 30 // 秒
	DefaultFail     = 3  // 连续失败几次算打不开
	MinInterval     = 30
	MaxInterval     = 3600
	MinFailAfter    = 1
	MaxFailAfter    = 10
	MaxPathLength   = 256
)

// CertRenewLookbackDays 判断证书有没有续期的回看天数：Agent 按它取证书剩余天数的历史，Master 随检测参数下发
const CertRenewLookbackDays = 3

// Target 一个入口的探测配置。没配置过的入口用默认值
type Target struct {
	Host            string `json:"host"`
	Path            string `json:"path"`
	Expect          string `json:"expect"`
	IntervalSeconds int    `json:"intervalSeconds"`
	FailAfter       int    `json:"failAfter"`
}

// DefaultTarget 没配置过的入口
func DefaultTarget(host string) Target {
	return Target{Host: host, Path: DefaultPath, Expect: DefaultExpect, IntervalSeconds: DefaultInterval, FailAfter: DefaultFail}
}

// ErrInvalidTarget 配置不合格
var ErrInvalidTarget = errors.New("探测配置不合格")

// Validate 路径只能是本域名下的绝对路径（不能借它去连别的地址）、取值在范围内
func (t Target) Validate() error {
	if err := ValidatePath(t.Path); err != nil {
		return err
	}
	if t.Expect != Expect2xx && t.Expect != Expect2xx3xx {
		return &TargetProblem{Field: "expect", Problem: ProblemNotAllowed, Params: map[string]any{"allowed": []string{Expect2xx, Expect2xx3xx}}}
	}
	if t.IntervalSeconds < MinInterval || t.IntervalSeconds > MaxInterval {
		return &TargetProblem{Field: "intervalSeconds", Problem: ProblemOutOfRange, Params: map[string]any{"min": MinInterval, "max": MaxInterval}}
	}
	if t.FailAfter < MinFailAfter || t.FailAfter > MaxFailAfter {
		return &TargetProblem{Field: "failAfter", Problem: ProblemOutOfRange, Params: map[string]any{"min": MinFailAfter, "max": MaxFailAfter}}
	}
	return nil
}

// 不合格的原因代码（页面按 字段 + 代码 写成话）
const (
	ProblemNotAbsolute = "not_absolute" // 路径不以 / 开头
	ProblemDoubleSlash = "double_slash" // 路径以 // 开头（会被当成另一个主机）
	ProblemTooLong     = "too_long"     // 参数 max
	ProblemBadChar     = "bad_char"     // 带 #、反斜杠或控制字符
	ProblemNotAllowed  = "not_allowed"  // 参数 allowed
	ProblemOutOfRange  = "out_of_range" // 参数 min、max
)

// TargetProblem 探测配置不合格的那一项：errors.Is(err, ErrInvalidTarget) 成立
type TargetProblem struct {
	Field   string // 请求里的字段名（path / expect / intervalSeconds / failAfter）
	Problem string
	Params  map[string]any
}

func (e *TargetProblem) Error() string {
	return fmt.Sprintf("%s：%s %s %v", ErrInvalidTarget.Error(), e.Field, e.Problem, e.Params)
}

func (e *TargetProblem) Unwrap() error { return ErrInvalidTarget }

// ValidatePath 以 / 开头、不以 // 开头（否则会被当成另一个主机）、不带 # 与控制字符、不超长
func ValidatePath(path string) error {
	problem := func(code string, params map[string]any) error {
		return &TargetProblem{Field: "path", Problem: code, Params: params}
	}
	switch {
	case path == "" || path[0] != '/':
		return problem(ProblemNotAbsolute, nil)
	case strings.HasPrefix(path, "//"):
		return problem(ProblemDoubleSlash, nil)
	case len(path) > MaxPathLength:
		return problem(ProblemTooLong, map[string]any{"max": MaxPathLength})
	case strings.ContainsAny(path, "#\\") || strings.IndexFunc(path, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0:
		return problem(ProblemBadChar, nil)
	}
	return nil
}

// TargetsResponse GET /agent/probe-targets 的响应：只含配置过的入口，其余 Agent 用默认值
type TargetsResponse struct {
	Targets []Target `json:"targets"`
}

// 失败的类别（Agent 按 Go 的错误类型判，⛔ 不比较错误文字）
const (
	ErrorDNS     = "dns"
	ErrorConnect = "connect"
	ErrorTLS     = "tls" // 加密握手没成，不是（或分不出是）下面三种证书问题；改版前的 Agent 三种都记成它
	// 握手只因为证书校验不过而没成：证书不受信任（自签、私有 CA）、过期（或还没生效）、与域名对不上。用浏览器打开会先看到警告
	ErrorCertUntrusted = "cert_untrusted"
	ErrorCertExpired   = "cert_expired"
	ErrorCertName      = "cert_name"
	ErrorTimeout       = "timeout"
	ErrorOther         = "other"
)

// 用哪种方式打开的
const (
	SchemeHTTPS = "https"
	SchemeHTTP  = "http" // 只开了 80 端口、没有 TLS 的入口
)

// Phases 一次探测四段各用了多久（毫秒）；没走到的段为 0
type Phases struct {
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	TLS     float64 `json:"tls"`
	TTFB    float64 `json:"ttfb"`
}

// Attempt 一次探测的结果
type Attempt struct {
	At         string `json:"at"` // RFC 3339
	Path       string `json:"path"`
	StatusCode int    `json:"statusCode"` // 没收到回应为 0
	ErrorType  string `json:"errorType"`  // 收到回应为空串
	// Scheme 用哪种方式打开的；空 = https（改版前的 Agent 只打 https、不带这一项）
	Scheme string `json:"scheme,omitempty"`
	// HeadersKnown 这次记下了回应头（收到回应、且是改版后的 Agent 探测的）；为 false 时下面两项不知道，不是「回应里没有」。
	// 改版前的 Agent 不带这三项（读出来为零值）；改版前的主控忽略它们
	HeadersKnown bool   `json:"headersKnown,omitempty"`
	Server       string `json:"server,omitempty"`      // 回应头 Server（截短）
	ContentType  string `json:"contentType,omitempty"` // 回应的媒体类型（不含参数）
}

// HostLatest query_probes/latest 一个入口的最近情况
type HostLatest struct {
	Host string `json:"host"`
	// Attempts 最近几次（新 → 旧）
	Attempts []Attempt `json:"attempts"`
	// Phases / TotalMs 最近一次的耗时
	Phases  Phases  `json:"phases"`
	TotalMs float64 `json:"totalMs"`
	// CertNotAfter 最近一次握手拿到的证书到期时间（RFC 3339）；没有拿到为空串
	CertNotAfter string `json:"certNotAfter"`
	// CertNotAfterMin 回看期内见过的最早到期时间：比现在的早 = 期间续过期
	CertNotAfterMin string `json:"certNotAfterMin"`
}

// Bucket query_probes/bars 与 series 的一格：次数按结果分，耗时取平均
type Bucket struct {
	At      string  `json:"at"` // 这一格的起点（RFC 3339）
	Count   int64   `json:"count"`
	Class2  int64   `json:"class2"`
	Class3  int64   `json:"class3"`
	Class4  int64   `json:"class4"`
	Class5  int64   `json:"class5"`
	Errors  int64   `json:"errors"` // 没收到回应
	Phases  Phases  `json:"phases"`
	TotalMs float64 `json:"totalMs"` // 平均总耗时
}

// FirstOpened query_probes/first_opened：一个入口在查的那段时间里第一次打开成功（2xx 或 3xx）的时刻；没有打开成功过的入口不列
type FirstOpened struct {
	Host string `json:"host"`
	At   string `json:"at"` // RFC 3339
}

// HostBuckets 一个入口按时间分格
type HostBuckets struct {
	Host    string   `json:"host"`
	Buckets []Bucket `json:"buckets"`
}
