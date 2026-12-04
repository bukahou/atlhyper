package command

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/distribution/reference"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

// 指令参数的共享定义。
//
// Command.Params 在传输上是一个 map，Master 填、Agent 读。两端各写各的键名很容易对不上
// （一端 tail_lines、另一端 tailLines，参数就静默失效）。带参数的指令在这里定义结构体：
// Master 用 ToParams 生成，Agent 用 ParseParams 解析，键名只有这一处。

// GetLogsParams get_logs 指令的参数
type GetLogsParams struct {
	Container    string `json:"container,omitempty"`    // 容器名，空则由 Agent 选主容器
	TailLines    int64  `json:"tailLines,omitempty"`    // 返回最后 N 行
	SinceSeconds int64  `json:"sinceSeconds,omitempty"` // 只返回最近 N 秒
	Timestamps   bool   `json:"timestamps,omitempty"`   // 每行带时间戳
	Previous     bool   `json:"previous,omitempty"`     // 读上一个容器实例的日志
}

// ToParams 转成 Command.Params
func (p GetLogsParams) ToParams() map[string]any {
	return toParams(p)
}

// ParseParams 把 Command.Params 解析进参数结构体
func ParseParams(params map[string]any, into any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// ParseParamsStrict 同 ParseParams，但多出的字段直接拒绝（写动作用：参数显式且类型化，⛔ 不认识的键悄悄丢掉）
func ParseParamsStrict(params map[string]any, into any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

// actionTargetKinds 这些写动作只对哪些对象类型做（下发方与执行方都按这一份核对）
var actionTargetKinds = map[string][]string{
	ActionScale:        {"Deployment", "StatefulSet"}, // DaemonSet 没有副本数
	ActionRestart:      WorkloadKinds,
	ActionUpdateImage:  WorkloadKinds,
	ActionSetResources: WorkloadKinds,
}

// WorkloadKinds 写动作能改的工作负载（Agent 的写入按这三种实现）
var WorkloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// CheckTargetKind 这个动作能不能对这种对象做；名单外的动作不限
func CheckTargetKind(action, kind string) error {
	kinds, limited := actionTargetKinds[action]
	if !limited {
		return nil
	}
	for _, k := range kinds {
		if k == kind {
			return nil
		}
	}
	return fmt.Errorf("%s 只能对 %v 做，收到 %q", action, kinds, kind)
}

func toParams(v any) map[string]any {
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	params := map[string]any{}
	if err := json.Unmarshal(raw, &params); err != nil {
		return map[string]any{}
	}
	return params
}

// MaxScaleReplicas 扩缩容允许的最大副本数：防止手误或越权把一个服务扩到集群装不下
const MaxScaleReplicas int32 = 100

// ScaleParams scale 指令的参数。
// 副本数是指针：缺了就是缺了，⛔ 不能当成 0 去执行（那等于把服务缩到零）
type ScaleParams struct {
	Replicas *int32 `json:"replicas"`
}

// ToParams 转成 Command.Params
func (p ScaleParams) ToParams() map[string]any {
	return toParams(p)
}

// Validate 发送前与执行前各调一次
func (p ScaleParams) Validate() error {
	return firstErr(p.Problems())
}

// Problems 副本数缺了或超出范围
func (p ScaleParams) Problems() []Problem {
	if p.Replicas == nil {
		return []Problem{{Field: "replicas", Code: ProblemRequired, Err: fmt.Errorf("replicas is required")}}
	}
	if *p.Replicas < 0 || *p.Replicas > MaxScaleReplicas {
		return []Problem{{Field: "replicas", Code: ProblemOutOfRange, Value: strconv.Itoa(int(*p.Replicas)),
			Err: fmt.Errorf("replicas must be between 0 and %d, got %d", MaxScaleReplicas, *p.Replicas)}}
	}
	return nil
}

// UpdateImageParams update_image 指令的参数
type UpdateImageParams struct {
	Container string `json:"container"` // 必填：改哪个容器由调用方明确指定，不由 Agent 猜
	Image     string `json:"image"`
}

// ToParams 转成 Command.Params
func (p UpdateImageParams) ToParams() map[string]any {
	return toParams(p)
}

// Validate 容器名按 K8s 规则、镜像按 OCI 引用规则解析，不合格的不发也不执行
func (p UpdateImageParams) Validate() error {
	return firstErr(p.Problems())
}

// Problems 容器名与镜像各报各的
func (p UpdateImageParams) Problems() []Problem {
	problems := containerProblems(p.Container)
	switch {
	case p.Image == "":
		problems = append(problems, Problem{Field: "image", Code: ProblemRequired, Err: fmt.Errorf("image is required")})
	default:
		if _, err := reference.ParseNormalizedNamed(p.Image); err != nil {
			problems = append(problems, Problem{Field: "image", Code: ProblemInvalidImage, Value: p.Image, Err: fmt.Errorf("invalid image reference %q: %w", p.Image, err)})
		}
	}
	return problems
}

// containerProblems 容器名必填、按 K8s 规则（换镜像与改资源同一套）
func containerProblems(container string) []Problem {
	if container == "" {
		return []Problem{{Field: "container", Code: ProblemRequired, Err: fmt.Errorf("container is required")}}
	}
	if errs := validation.IsDNS1123Label(container); len(errs) > 0 {
		return []Problem{{Field: "container", Code: ProblemInvalidName, Value: container,
			Err: fmt.Errorf("invalid container name %q: %s", container, strings.Join(errs, "; "))}}
	}
	return nil
}

// SetResourcesParams set_resources 指令的参数：只改一个容器的 requests / limits（只写要改的项）
type SetResourcesParams struct {
	Container string            `json:"container"` // 必填：改哪个容器由调用方明确指定
	Requests  map[string]string `json:"requests,omitempty"`
	Limits    map[string]string `json:"limits,omitempty"`
}

// ToParams 转成 Command.Params
func (p SetResourcesParams) ToParams() map[string]any {
	return toParams(p)
}

// ResourceKeys set_resources 能改的资源项
var ResourceKeys = map[string]bool{"cpu": true, "memory": true}

// Validate 容器名按 K8s 规则；只许 cpu / memory，取值按 K8s 的数量写法解析；至少改一项
func (p SetResourcesParams) Validate() error {
	return firstErr(p.Problems())
}

// Problems 容器名、每个资源项、上限低于申请的项各报各的（requests 在前、limits 在后，项按名字排）
func (p SetResourcesParams) Problems() []Problem {
	problems := containerProblems(p.Container)
	if len(p.Requests)+len(p.Limits) == 0 {
		return append(problems, Problem{Code: ProblemNothingToChange, Err: fmt.Errorf("requests or limits is required")})
	}
	for _, part := range []struct {
		name string
		m    map[string]string
	}{{"requests", p.Requests}, {"limits", p.Limits}} {
		keys := make([]string, 0, len(part.m))
		for k := range part.m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if pr, bad := quantityProblem(part.name, k, part.m[k]); bad {
				problems = append(problems, pr)
			}
		}
	}
	if below := LimitsBelowRequests(p.Requests, p.Limits); len(below) > 0 {
		err := CheckLimitsCoverRequests(p.Requests, p.Limits)
		for _, k := range below {
			problems = append(problems, Problem{Field: "limits." + k, Code: ProblemLimitBelowRequest, Key: k, Value: p.Limits[k], Err: err})
		}
	}
	return problems
}

// quantityProblem 一个资源项：只许 cpu / memory，按 K8s 的数量写法解析，要大于 0
func quantityProblem(part, key, value string) (Problem, bool) {
	pr := Problem{Field: part + "." + key, Key: key, Value: value}
	if !ResourceKeys[key] {
		pr.Code, pr.Err = ProblemUnknownResource, fmt.Errorf("%s.%s: only cpu and memory can be set", part, key)
		return pr, true
	}
	q, err := resource.ParseQuantity(value)
	if err != nil {
		pr.Code, pr.Err = ProblemInvalidQuantity, fmt.Errorf("%s.%s: invalid quantity %q: %w", part, key, value, err)
		return pr, true
	}
	if q.Sign() <= 0 {
		pr.Code, pr.Err = ProblemNotPositive, fmt.Errorf("%s.%s must be positive, got %q", part, key, value)
		return pr, true
	}
	return pr, false
}

// LimitsBelowRequests 同一项既有申请又有上限、而上限低于申请的那些项（按名字排；K8s 不接受这样的容器）。
// 下发方按请求里给的两边核对，执行方按改完的容器核对，批准前的预览按快照里改完的容器核对
func LimitsBelowRequests(requests, limits map[string]string) []string {
	var keys []string
	for k, r := range requests {
		l := limits[k]
		if r == "" || l == "" {
			continue
		}
		rq, err1 := resource.ParseQuantity(r)
		lq, err2 := resource.ParseQuantity(l)
		if err1 != nil || err2 != nil {
			continue // 写法不对由各自的校验报
		}
		if lq.Cmp(rq) < 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// CheckLimitsCoverRequests 见 LimitsBelowRequests：有一项上限低于申请就报错
func CheckLimitsCoverRequests(requests, limits map[string]string) error {
	if keys := LimitsBelowRequests(requests, limits); len(keys) > 0 {
		return fmt.Errorf("%s: limit must not be below request (requests %v, limits %v)", strings.Join(keys, ", "), requests, limits)
	}
	return nil
}
