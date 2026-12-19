package command

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	uidA = "00000000-0000-0000-0000-00000000000a"
	uidB = "00000000-0000-0000-0000-00000000000b"
)

// guardedService 对象现在是 uid / generation；记下每一次真正的写
type guardedService struct {
	*commandService
	writes []string
	reads  int
}

func newGuardedService(uid string, generation int64, readErr error) *guardedService {
	g := &guardedService{}
	g.commandService = &commandService{podRepo: &mock.PodRepository{}, genericRepo: &mock.GenericRepository{
		WorkloadIdentityFn: func(context.Context, string, string, string) (string, int64, error) {
			g.reads++
			return uid, generation, readErr
		},
		ScaleWorkloadFn: func(context.Context, string, string, string, int32) error {
			g.writes = append(g.writes, "scale")
			return nil
		},
		RestartWorkloadFn: func(context.Context, string, string, string) error {
			g.writes = append(g.writes, "restart")
			return nil
		},
		UpdateWorkloadImageFn: func(context.Context, string, string, string, string, string) error {
			g.writes = append(g.writes, "update_image")
			return nil
		},
		SetWorkloadResourcesFn: func(context.Context, string, string, string, string, map[string]string, map[string]string) error {
			g.writes = append(g.writes, "set_resources")
			return nil
		},
		DeletePodFn: func(context.Context, string, string, model.DeleteOptions) error {
			g.writes = append(g.writes, "delete")
			return nil
		},
	}}
	return g
}

// decodeWire 按线上的 JSON 解出指令（与 Agent 拉取指令时同一种解析）
func decodeWire(t *testing.T, wire string) *command.Command {
	t.Helper()
	var cmd command.Command
	if err := json.Unmarshal([]byte(wire), &cmd); err != nil {
		t.Fatal(err)
	}
	return &cmd
}

// 写指令带着期望的对象（UID 与 generation）：执行方写之前自己再读一次对象比对，不是期望的那一个就不写，
// 回报失败类别（Master 按它记方案的说明代码）。对照：是期望的那一个照常写
func TestExecute_WriteChecksExpectedTarget(t *testing.T) {
	writes := map[string]string{
		"scale":         `"action":"scale","params":{"replicas":3}`,
		"restart":       `"action":"restart"`,
		"update_image":  `"action":"update_image","params":{"container":"app","image":"registry.example.com/shop/checkout:2"}`,
		"set_resources": `"action":"set_resources","params":{"container":"app","limits":{"memory":"1Gi"}}`,
	}
	for action, body := range writes {
		for _, tc := range []struct {
			name      string
			uid       string
			gen       int64
			wantWrite bool
			wantCode  string
		}{
			{"对象已删掉重建", uidB, 1, false, command.CodeTargetReplaced},
			{"设定在下发之后被改过", uidA, 5, false, command.CodeTargetChanged},
			{"对照：是期望的那一个", uidA, 4, true, ""},
		} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				g := newGuardedService(tc.uid, tc.gen, nil)
				cmd := decodeWire(t, `{"id":"cmd-1",`+body+`,"kind":"Deployment","namespace":"shop","name":"checkout","source":"web",
					"expect":{"uid":"`+uidA+`","generation":4}}`)
				result := g.Execute(context.Background(), cmd)
				if wrote := len(g.writes) > 0; wrote != tc.wantWrite || result.Success != tc.wantWrite || result.Code != tc.wantCode {
					t.Fatalf("写了 %v（期望 %v）：%+v", g.writes, tc.wantWrite, result)
				}
				if g.reads != 1 {
					t.Errorf("写之前读一次对象：读了 %d 次", g.reads)
				}
			})
		}
	}
}

// 读不到对象：核对不了就不写，按读的错误归类；期望用在核对不了的对象类型上：拒绝
func TestExecute_ExpectUnverifiableNotWritten(t *testing.T) {
	notFound := apierrors.NewNotFound(schema.GroupResource{Group: "apps", Resource: "deployments"}, "checkout")
	for _, tc := range []struct {
		name     string
		readErr  error
		wire     string
		wantCode string
	}{
		{"对象不在", notFound, `{"id":"c1","action":"restart","kind":"Deployment","namespace":"shop","name":"checkout","source":"web","expect":{"uid":"` + uidA + `"}}`, command.CodeNotFound},
		{"读失败", errors.New("connection reset"), `{"id":"c2","action":"restart","kind":"Deployment","namespace":"shop","name":"checkout","source":"web","expect":{"generation":4}}`, command.CodeFailed},
		{"核对不了的类型", nil, `{"id":"c3","action":"delete","kind":"Pod","namespace":"shop","name":"checkout-0","source":"web","expect":{"uid":"` + uidA + `"}}`, command.CodeRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGuardedService(uidA, 4, tc.readErr)
			result := g.Execute(context.Background(), decodeWire(t, tc.wire))
			if len(g.writes) > 0 || result.Success || result.Code != tc.wantCode {
				t.Fatalf("不该写：%v %+v，期望类别 %s", g.writes, result, tc.wantCode)
			}
		})
	}
}

// 两个方向都兼容：旧版 Master 的写指令没有 expect → 不读对象、照旧执行（改版前的行为）；
// 带了 expect、但只带其中一项的（快照来自旧版 Agent 没有 generation、改版前的方案没记 UID）只比带了的那一项。
// 新版 Master 的指令交给旧版 Agent 的那一侧见 model_v3/command 的 TestCommandExpect_BothDirections
func TestExecute_ExpectCompat(t *testing.T) {
	g := newGuardedService(uidB, 9, nil)
	result := g.Execute(context.Background(), decodeWire(t, `{"id":"c1","action":"scale","kind":"Deployment","namespace":"shop","name":"checkout","source":"web","params":{"replicas":2}}`))
	if !result.Success || len(g.writes) != 1 || g.reads != 0 {
		t.Fatalf("旧版 Master 的指令照旧执行、不读对象：%v reads=%d %+v", g.writes, g.reads, result)
	}
	g = newGuardedService(uidA, 9, nil)
	result = g.Execute(context.Background(), decodeWire(t, `{"id":"c2","action":"restart","kind":"Deployment","namespace":"shop","name":"checkout","source":"web","expect":{"uid":"`+uidA+`"}}`))
	if !result.Success || len(g.writes) != 1 {
		t.Fatalf("只带 UID：generation 不比，照常写：%v %+v", g.writes, result)
	}
	// 读类指令不核对（期望只对写）
	g = newGuardedService(uidB, 9, nil)
	result = g.Execute(context.Background(), decodeWire(t, `{"id":"c3","action":"get_configmap","kind":"ConfigMap","namespace":"shop","name":"checkout-config","source":"web","expect":{"uid":"`+uidA+`"}}`))
	if g.reads != 0 || result.Code == command.CodeTargetReplaced {
		t.Fatalf("读类指令不核对：reads=%d %+v", g.reads, result)
	}
}
