package collectorconfig

import (
	"fmt"
	"maps"
	"slices"

	"sigs.k8s.io/yaml"
)

// layouts 各角色的配置由什么拼成。加一种角色：写一个从 Params 到 config 的函数，在这里登记
var layouts = map[Role]func(Params) config{
	RoleStation: stationConfig,
}

func roleNames() []string {
	names := make([]string, 0, len(layouts))
	for _, role := range slices.Sorted(maps.Keys(layouts)) {
		names = append(names, string(role))
	}
	return names
}

// Render 按参数生成采集器的配置文件；参数不对时说清是哪几项
func Render(p Params) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("采集器配置的参数不对：%w", err)
	}
	content, err := yaml.Marshal(layouts[p.Role](p))
	if err != nil {
		return nil, fmt.Errorf("写成 YAML：%w", err)
	}
	return content, nil
}
