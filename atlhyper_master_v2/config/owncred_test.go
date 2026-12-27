package config

import (
	"reflect"
	"testing"

	"AtlHyper/model_v3/owncred/owncredtest"
)

// 凭据名单与配置对得上：名字像凭据的变量都在名单里（见 owncred）
func TestCredentialVariablesAreListed(t *testing.T) {
	for _, name := range owncredtest.UnlistedIn(reflect.TypeFor[AppConfig]()) {
		t.Errorf("%s 看着是凭据，没列进 owncred；不是凭据的写进 owncredtest 的说明名单", name)
	}
}
