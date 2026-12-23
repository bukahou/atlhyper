package command

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
)

const uidA = "00000000-0000-0000-0000-00000000000a"

// decodeWire 按线上的 JSON 解出指令（与 Agent 拉取指令时同一种解析）
func decodeWire(t *testing.T, wire string) *command.Command {
	t.Helper()
	var cmd command.Command
	if err := json.Unmarshal([]byte(wire), &cmd); err != nil {
		t.Fatal(err)
	}
	return &cmd
}

// 每种写指令都把指令号、建立的时刻与期望的对象交给真正写的那一步核对（核对本身的测试在 sdk/impl/k8s）
func TestExecute_WritesCarryGuard(t *testing.T) {
	for action, body := range map[string]string{
		"scale":         `"action":"scale","params":{"replicas":3}`,
		"restart":       `"action":"restart"`,
		"update_image":  `"action":"update_image","params":{"container":"app","image":"registry.example.com/shop/checkout:2"}`,
		"set_resources": `"action":"set_resources","params":{"container":"app","limits":{"memory":"1Gi"}}`,
	} {
		t.Run(action, func(t *testing.T) {
			repo := &mock.GenericRepository{}
			svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: repo}
			res := svc.Execute(context.Background(), decodeWire(t, `{"id":"cmd-1",`+body+`,"kind":"Deployment","namespace":"shop","name":"checkout","source":"web",
				"createdAt":"2026-12-22T12:00:00Z","expect":{"uid":"`+uidA+`","generation":4}}`))
			if !res.Success || len(repo.Guards) != 1 {
				t.Fatalf("%+v，写了 %d 次", res, len(repo.Guards))
			}
			g := repo.Guards[0]
			if g.CommandID != "cmd-1" || g.IssuedAt.IsZero() || g.Expect == nil || g.Expect.UID != uidA || g.Expect.Generation == nil || *g.Expect.Generation != 4 {
				t.Errorf("护栏：%+v", g)
			}
		})
	}
}

// 期望用在核对不了的对象类型上：不执行。旧版 Master 的写指令没有期望：照常执行。
// 新版 Master 的指令交给旧版 Agent 的那一侧见 model_v3/command 的 TestCommandExpect_BothDirections
func TestExecute_ExpectOnUnsupportedKindRejected(t *testing.T) {
	repo := &mock.GenericRepository{}
	svc := &commandService{podRepo: &mock.PodRepository{}, genericRepo: repo}
	res := svc.Execute(context.Background(), decodeWire(t, `{"id":"c3","action":"delete","kind":"Pod","namespace":"shop","name":"checkout-0","source":"web","expect":{"uid":"`+uidA+`"}}`))
	if res.Success || res.Code != command.CodeRejected || len(repo.Guards) != 0 {
		t.Errorf("核对不了的类型：%+v", res)
	}
	res = svc.Execute(context.Background(), decodeWire(t, `{"id":"c1","action":"scale","kind":"Deployment","namespace":"shop","name":"checkout","source":"web","params":{"replicas":2}}`))
	if !res.Success || len(repo.Guards) != 1 || repo.Guards[0].Expect != nil {
		t.Errorf("没有期望的照常执行：%+v", res)
	}
}
