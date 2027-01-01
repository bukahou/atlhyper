package collectorconfig

import (
	"fmt"

	"sigs.k8s.io/yaml"
)

// Render 按参数生成采集器的配置文件；参数不对时说清是哪几项
func Render(p Params) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("采集器配置的参数不对：%w", err)
	}
	content, err := yaml.Marshal(p.layout())
	if err != nil {
		return nil, fmt.Errorf("写成 YAML：%w", err)
	}
	return content, nil
}
