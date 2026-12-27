package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const contentPlaceholder = "placeholder-value"

// giveEverything 一个什么都照给的 Station；seen 记它收到了哪些对象
type giveEverything struct {
	mq.Producer
	seen []string
}

func (b *giveEverything) EnqueueCommand(_, _ string, cmd *command.Command) error {
	b.seen = append(b.seen, cmd.Name)
	return nil
}

func (b *giveEverything) WaitCommandResult(context.Context, string, time.Duration) (*command.Result, error) {
	return &command.Result{Success: true, Output: `{"password":"` + contentPlaceholder + `"}`}, nil
}

type noHistory struct {
	database.CommandHistoryRepository
}

func (noHistory) Create(context.Context, *database.CommandHistory) error { return nil }

type onlineWith struct{ snap *cluster.ClusterSnapshot }

func (onlineWith) IsClusterOnline(string) bool                            { return true }
func (o onlineWith) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return o.snap, nil }

// AtlHyper 自己用的 Secret 哪一级都看不到内容，管理员也一样；别的 Secret 照旧 2 级起能看
func TestSecretContent_OwnSecretsForNobody(t *testing.T) {
	named := func(name string, keys ...string) cluster.Secret {
		return cluster.Secret{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: name}, DataKeys: keys}
	}
	snap := &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "ops", Name: "main-0"}, Containers: []cluster.PodContainerDetail{{
			Envs: []cluster.EnvVar{{Name: "MASTER_ENCRYPTION_KEY", ValueFrom: "secret:own"}}}}}},
		Secrets: []cluster.Secret{named("own", "sealing"), named("app", "password")},
	}
	for level := middleware.RoleMember - 1; level <= middleware.RoleAdmin; level++ {
		_, h, svc := testRouterWithStub(t)
		bus := &giveEverything{}
		svc.run = operations.NewCommandService(bus, noHistory{}, onlineWith{snap}).ExecuteCommandSync
		read := func(name string) (int, string) {
			req := httptest.NewRequest(http.MethodPost, "/api/v2/ops/secrets/data", strings.NewReader(`{"clusterId":"c1","namespace":"ops","name":"`+name+`"}`))
			if level >= middleware.RoleMember {
				req.Header.Set("Authorization", testBearer(int64(level+1)))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec.Code, rec.Body.String()
		}
		status, body := read("own")
		if status == http.StatusOK || strings.Contains(body, contentPlaceholder) || len(bus.seen) != 0 {
			t.Errorf("%d 级读自己的：%d %s，下发了 %v", level, status, body, bus.seen)
		}
		var failure struct{ Code string }
		_ = json.Unmarshal([]byte(body), &failure)
		if level >= middleware.RoleOperator && (status != http.StatusConflict || failure.Code != command.CodeWithheld) {
			t.Errorf("%d 级读自己的应写明为什么：%d %s", level, status, body)
		}
		status, body = read("app")
		if allowed := level >= middleware.RoleOperator; allowed != (status == http.StatusOK && strings.Contains(body, contentPlaceholder)) {
			t.Errorf("%d 级读别的应用的：%d %s", level, status, body)
		}
	}
}
