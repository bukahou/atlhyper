package command

import "fmt"

// maxConformanceServiceLength 服务名的上限（与环境名同一个上限，防止超长参数进查询）
const maxConformanceServiceLength = 256

// CheckConformanceParams check_conformance 指令的参数：现查哪个服务（链路里的服务名；各命名空间、各环境的同名服务一起查）
type CheckConformanceParams struct {
	Service string `json:"service"`
}

// ToParams 转成 Command.Params
func (p CheckConformanceParams) ToParams() map[string]any { return toParams(p) }

// Validate 服务名必填、有上限
func (p CheckConformanceParams) Validate() error {
	if p.Service == "" {
		return fmt.Errorf("要给出服务名")
	}
	if len(p.Service) > maxConformanceServiceLength {
		return fmt.Errorf("服务名不超过 %d 个字符", maxConformanceServiceLength)
	}
	return nil
}
