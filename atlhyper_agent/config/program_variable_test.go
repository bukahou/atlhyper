package config

import (
	"reflect"
	"strings"
	"testing"

	"AtlHyper/model_v3/owncred"
)

// 每台节点上的 Agent 不带凭据，靠它的变量认出来（owncred.IsProgramVariable）：认的那个要是必填的，改了名字这里会红
func TestNodeAgentIsRecognisable(t *testing.T) {
	typ := reflect.TypeFor[agentCollectorEnv]()
	for i := range typ.NumField() {
		name, options, _ := strings.Cut(typ.Field(i).Tag.Get("env"), ",")
		if owncred.IsProgramVariable(name) && strings.Contains(options, "required") {
			return
		}
	}
	t.Error("每台节点上的 Agent 必填的变量里没有一个能认出它是 AtlHyper 自己的")
}
