package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

type refusingRunner struct{}

func (refusingRunner) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	return nil, model.ErrOwnCredentials
}

// 要读的是 AtlHyper 自己的凭据：不论在哪一侧被挡下，给模型的都是同一句，当成参数不对退回去（不当成工具坏了）
func TestQueryCluster_OwnCredentials(t *testing.T) {
	refused := toolkit.NewRegistry()
	refused.Register(queryClusterTool(Deps{Commands: refusingRunner{}, ToolTimeout: time.Second}))
	for name, reg := range map[string]*toolkit.Registry{
		"主控没有下发":        refused,
		"Station 没有交出来": clusterRegistry(&recordingRunner{result: &command.Result{Code: command.CodeWithheld, Error: "x"}}),
	} {
		_, err := call(reg, allowAll, `{"action":"get_configmap","kind":"ConfigMap","namespace":"ns","name":"c"}`)
		if !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), errOwnCredentials) {
			t.Errorf("%s：%v", name, err)
		}
	}
}
