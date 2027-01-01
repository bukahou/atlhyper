package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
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

// AtlHyper 自己用的 Secret 哪一级都看不到内容，管理员也一样；别的 Secret 的内容 3 级才能看
func TestSecretContent_OwnSecretsForNobody(t *testing.T) {
	named := func(name string, keys ...string) cluster.Secret {
		return cluster.Secret{CommonMeta: kube.CommonMeta{Namespace: "ops", Name: name}, DataKeys: keys}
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
		if level >= middleware.RoleAdmin && (status != http.StatusConflict || failure.Code != command.CodeWithheld) {
			t.Errorf("%d 级读自己的应写明为什么：%d %s", level, status, body)
		}
		status, body = read("app")
		if allowed := level >= middleware.RoleAdmin; allowed != (status == http.StatusOK && strings.Contains(body, contentPlaceholder)) {
			t.Errorf("%d 级读别的应用的：%d %s", level, status, body)
		}
	}
}

// Secret 的内容 3 级，ConfigMap 的内容、Secret 有哪些与有哪些键 2 级；不够级的不下发
func TestConfigContent_LevelsOfSecretAndConfigMap(t *testing.T) {
	for _, c := range []struct {
		method, path string
		from         int
	}{
		{http.MethodPost, "/api/v2/ops/secrets/data", middleware.RoleAdmin},
		{http.MethodPost, "/api/v2/ops/configmaps/data", middleware.RoleOperator},
		{http.MethodGet, "/api/v2/secrets?cluster_id=c1", middleware.RoleOperator},
		{http.MethodGet, "/api/v2/secrets/detail?cluster_id=c1&namespace=ops&name=app", middleware.RoleOperator},
	} {
		for level := middleware.RoleMember - 1; level <= middleware.RoleAdmin; level++ {
			_, h, svc := testRouterWithStub(t)
			bus := &giveEverything{}
			svc.run = operations.NewCommandService(bus, noHistory{}, onlineWith{&cluster.ClusterSnapshot{}}).ExecuteCommandSync
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(`{"clusterId":"c1","namespace":"ops","name":"app"}`))
			if level >= middleware.RoleMember {
				req.Header.Set("Authorization", testBearer(int64(level+1)))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			refused := rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized
			if refused != (level < c.from) || refused && len(bus.seen) != 0 {
				t.Errorf("%d 级 %s：%d，下发了 %v", level, c.path, rec.Code, bus.seen)
			}
			if strings.Contains(rec.Body.String(), contentPlaceholder) != (level >= c.from && c.method == http.MethodPost) {
				t.Errorf("%d 级 %s 给出的内容不对：%s", level, c.path, rec.Body.String())
			}
		}
	}
}
