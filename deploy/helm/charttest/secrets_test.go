package charttest

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
)

const (
	secretName = releaseName + "-secrets"
	claimName  = releaseName + "-controller-data"
)

var secretKeys = []string{"MASTER_ADMIN_PASSWORD", "MASTER_JWT_SECRET", "MASTER_ENCRYPTION_KEY", "AGENT_MASTER_TOKEN", "CLICKHOUSE_PASSWORD"}

func existingSecretData() map[string]string {
	data := map[string]string{}
	for _, key := range secretKeys {
		data[key] = "kept-" + key
	}
	return data
}

func renderedSecret(t *testing.T, r render) map[string]string {
	t.Helper()
	secret := get[*corev1.Secret](t, mustRender(t, r), "Secret", secretName)
	data := map[string]string{}
	for k, v := range secret.Data {
		data[k] = string(v)
	}
	return data
}

// 第一次装：生成全部密钥，形状够长、令牌主控收得下，两次安装不一样；卸载时留下（与数据卷同进退）
func TestSecret_GeneratedOnFirstInstall(t *testing.T) {
	cluster := newFakeCluster(t)
	ms := mustRender(t, render{cluster: cluster})
	secret := get[*corev1.Secret](t, ms, "Secret", secretName)
	claim := get[*corev1.PersistentVolumeClaim](t, ms, "PersistentVolumeClaim", claimName)
	for name, annotations := range map[string]map[string]string{"Secret": secret.Annotations, "主控的数据卷": claim.Annotations} {
		if annotations["helm.sh/resource-policy"] != "keep" {
			t.Errorf("%s 卸载时要留下", name)
		}
	}
	if len(secret.Data) != len(secretKeys) {
		t.Errorf("Secret 应当正好有 %v", secretKeys)
	}
	for _, key := range secretKeys {
		if len(secret.Data[key]) < 24 {
			t.Errorf("%s 太短", key)
		}
	}
	if _, err := clustertoken.FromPlaintext(string(secret.Data["AGENT_MASTER_TOKEN"])); err != nil {
		t.Errorf("主控收不下生成的令牌：%v", err)
	}
	again := renderedSecret(t, render{cluster: cluster})
	for _, key := range secretKeys {
		if again[key] == string(secret.Data[key]) {
			t.Errorf("%s 两次安装相同，不是随机的", key)
		}
	}
}

// 集群里已有 Secret：升级、卸载后重装都逐字沿用
func TestSecret_ReusedWhenPresent(t *testing.T) {
	want := existingSecretData()
	for name, upgrade := range map[string]bool{"升级": true, "卸载后重装": false} {
		t.Run(name, func(t *testing.T) {
			cluster := newFakeCluster(t).withSecret(secretName, want).withClaim(claimName)
			got := renderedSecret(t, render{cluster: cluster, upgrade: upgrade})
			for _, key := range secretKeys {
				if got[key] != want[key] {
					t.Errorf("%s 变了", key)
				}
			}
		})
	}
}

// 读不到原来的密钥时渲染失败，⛔ 不生成新的
func TestSecret_NeverRegeneratedSilently(t *testing.T) {
	missingOne := existingSecretData()
	delete(missingOne, "MASTER_ENCRYPTION_KEY")
	tests := []struct {
		name    string
		r       render
		wantErr string
	}{
		{"连不上集群（helm template、Argo CD）", render{}, "secrets.existingSecret is required"},
		{"连不上集群时升级", render{upgrade: true}, "secrets.existingSecret is required"},
		{"升级时 Secret 没了", render{cluster: newFakeCluster(t), upgrade: true}, "is gone"},
		{"重装时数据卷还在、Secret 没了", render{cluster: newFakeCluster(t).withClaim(claimName)}, "is gone"},
		{"Secret 里缺了一项", render{cluster: newFakeCluster(t).withSecret(secretName, missingOne), upgrade: true}, "has no MASTER_ENCRYPTION_KEY"},
		{"没有读 Secret 的权限", render{cluster: &fakeCluster{}, upgrade: true}, "forbidden"},
	}
	forbidden := newFakeCluster(t)
	forbidden.forbidSecrets = true
	tests[len(tests)-1].r.cluster = forbidden
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.r.run(t)
			if err == nil {
				t.Fatal("应当渲染失败")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.wantErr)) {
				t.Errorf("原因不对：%v", err)
			}
		})
	}
}

// 给了现有的 Secret：不建自己的，处处引用给的那一个；不用连集群也能渲染
func TestSecret_ExistingSecretOnlyReferenced(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=my-secret"}})
	if ms.find("Secret", secretName) != nil {
		t.Error("不该再建 Secret")
	}
	refs := 0
	for _, m := range ms {
		for _, ref := range secretRefs(m.object) {
			refs++
			if ref.Name != "my-secret" {
				t.Errorf("%s/%s 引用的是 %s", m.kind, m.name, ref.Name)
			}
		}
	}
	if refs == 0 {
		t.Fatal("一处引用都没找到，这条测试没有起作用")
	}
}

// 外接 ClickHouse 的密码：给了就用给的，升级时也能换
func TestSecret_ExternalClickHousePassword(t *testing.T) {
	cluster := newFakeCluster(t).withSecret(secretName, existingSecretData())
	got := renderedSecret(t, render{cluster: cluster, upgrade: true, set: []string{
		"clickhouse.enabled=false", "clickhouse.externalEndpoint=clickhouse.example.com:9000", "clickhouse.externalPassword=placeholder1"}})
	if got["CLICKHOUSE_PASSWORD"] != "placeholder1" || got["MASTER_JWT_SECRET"] != "kept-MASTER_JWT_SECRET" {
		t.Errorf("应当只换 ClickHouse 的密码：%v", got)
	}
}
