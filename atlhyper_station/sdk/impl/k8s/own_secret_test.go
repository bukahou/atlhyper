package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"

	k8srepo "AtlHyper/atlhyper_station/repository/k8s"
	"AtlHyper/atlhyper_station/service"
	commandsvc "AtlHyper/atlhyper_station/service/command"
	"AtlHyper/model/command"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// secretHolder 测试里每个 Secret 的值都是它：结果里出现就是内容给出去了
const secretHolder = "placeholder-value"

func secretOf(namespace, name string, kind corev1.SecretType, keys ...string) *corev1.Secret {
	s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}, Type: kind, Data: map[string][]byte{}}
	for _, k := range keys {
		s.Data[k] = []byte(secretHolder)
	}
	return s
}

func podWith(namespace, name string, spec corev1.PodSpec) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}, Spec: spec}
}

func envFromKey(variable, secret, key string) corev1.EnvVar {
	return corev1.EnvVar{Name: variable, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: key}}}
}

func wholeSecret(name, prefix string) corev1.EnvFromSource {
	return corev1.EnvFromSource{Prefix: prefix, SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}}}
}

// platformObjects 一套装在 platform 命名空间里的 AtlHyper（名字都不是默认的），旁边还有别的应用；
// Station 自己的命名空间是 station（主控装在别处的装法）
func platformObjects() []runtime.Object {
	controller := podWith("platform", "ops-7d9f", corev1.PodSpec{
		ImagePullSecrets: []corev1.LocalObjectReference{{Name: "registry"}},
		Containers: []corev1.Container{{Name: "main",
			Env:     []corev1.EnvVar{envFromKey("MASTER_JWT_SECRET", "one", "signing"), envFromKey("MASTER_ENCRYPTION_KEY", "one", "sealing")},
			EnvFrom: []corev1.EnvFromSource{wholeSecret("whole", "")}}},
		Volumes: []corev1.Volume{
			{Name: "app-key", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "mounted"}}},
			{Name: "mixed", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{Sources: []corev1.VolumeProjection{
				{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "projected"}}}}}}},
		},
	})
	station := podWith("station", "station-0", corev1.PodSpec{
		InitContainers: []corev1.Container{{Name: "collector", Env: []corev1.EnvVar{envFromKey("CLICKHOUSE_PASSWORD", "store", "password")}}},
		Containers:     []corev1.Container{{Name: "station", Env: []corev1.EnvVar{envFromKey("AGENT_MASTER_TOKEN", "token", "t")}}},
	})
	// 凭据整份引入、键带前缀才凑成变量名的一套
	prefixed := podWith("prefixed", "ops-0", corev1.PodSpec{Containers: []corev1.Container{{Name: "main",
		EnvFrom: []corev1.EnvFromSource{wholeSecret("suffixes", "MASTER_")}, Env: []corev1.EnvVar{envFromKey("X", "extra", "x")}}}})
	shop := podWith("shop", "checkout-0", corev1.PodSpec{Containers: []corev1.Container{{Name: "app",
		Env: []corev1.EnvVar{envFromKey("DB_PASSWORD", "db", "password")}, EnvFrom: []corev1.EnvFromSource{wholeSecret("gone", "")}}}})
	return []runtime.Object{controller, station, prefixed, shop,
		podWith("platform", "grafana-0", corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Env: []corev1.EnvVar{envFromKey("GF_PASSWORD", "grafana", "password")}}}}),
		secretOf("platform", "one", corev1.SecretTypeOpaque, "signing", "sealing"),
		secretOf("platform", "whole", corev1.SecretTypeOpaque, "extra"),
		secretOf("platform", "mounted", corev1.SecretTypeOpaque, "key.pem"),
		secretOf("platform", "projected", corev1.SecretTypeOpaque, "x"),
		secretOf("platform", "registry", corev1.SecretTypeDockerConfigJson, ".dockerconfigjson"),
		secretOf("platform", "sh.helm.release.v1.ops.v3", "helm.sh/release.v1", "release"),
		secretOf("platform", "ops-account", corev1.SecretTypeServiceAccountToken, "token"),
		secretOf("platform", "grafana", corev1.SecretTypeOpaque, "password"),
		secretOf("station", "token", corev1.SecretTypeOpaque, "t"),
		secretOf("station", "store", corev1.SecretTypeOpaque, "password"),
		secretOf("station", "spare", corev1.SecretTypeOpaque, "x"),
		secretOf("prefixed", "suffixes", corev1.SecretTypeOpaque, "JWT_SECRET", "ENCRYPTION_KEY"),
		secretOf("prefixed", "extra", corev1.SecretTypeOpaque, "x"),
		secretOf("backup", "copied", corev1.SecretTypeOpaque, "MASTER_ENCRYPTION_KEY", "note"),
		secretOf("shop", "db", corev1.SecretTypeOpaque, "password"),
		secretOf("shop", "sh.helm.release.v1.shop.v1", "helm.sh/release.v1", "release"),
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "platform", Name: "settings"}, Data: map[string]string{"MASTER_TIMEZONE": "UTC", "AGENT_CLICKHOUSE_ENDPOINT": "clickhouse://127.0.0.1:9000"}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "platform", Name: "careless"}, Data: map[string]string{"MASTER_ADMIN_PASSWORD": secretHolder}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "platform", Name: "address"}, Data: map[string]string{"AGENT_CLICKHOUSE_ENDPOINT": "clickhouse://reader:" + secretHolder + "@db:9000"}},
	}
}

func readerFor(cs *fake.Clientset, stationNamespace string) service.CommandService {
	client := &Client{clientset: cs}
	return commandsvc.NewCommandService(commandsvc.Deps{ClusterID: "c1", Pods: k8srepo.NewPodRepository(client), Generic: k8srepo.NewGenericRepository(client)}, commandsvc.WithOwnNamespace(stationNamespace))
}

func readContent(svc service.CommandService, action, namespace, name string) *command.Result {
	return svc.Execute(context.Background(), &command.Command{ID: "r", ClusterID: "c1", Action: action, Source: command.SourceWeb, Namespace: namespace, Name: name})
}

func TestReadSecret_OwnSecretsAreWithheld(t *testing.T) {
	svc := readerFor(fake.NewSimpleClientset(platformObjects()...), "station")
	for _, c := range []struct {
		namespace, name string
		withheld        bool
	}{
		{"platform", "one", true},                       // 单项引用
		{"platform", "whole", true},                     // 整份引入
		{"platform", "mounted", true},                   // 卷
		{"platform", "projected", true},                 // 合起来的卷
		{"platform", "registry", true},                  // 拉镜像
		{"platform", "sh.helm.release.v1.ops.v3", true}, // 发布记录里有装出来的 Secret
		{"platform", "ops-account", true},               // 账号的令牌
		{"platform", "grafana", false},                  // 同一个命名空间里别的应用的
		{"station", "token", true},
		{"station", "store", true}, // sidecar 引用的
		{"station", "spare", false},
		{"prefixed", "suffixes", true},
		{"prefixed", "extra", true},
		{"backup", "copied", true}, // 没有 Pod 在用的副本
		{"shop", "db", false},
		{"shop", "sh.helm.release.v1.shop.v1", false},
	} {
		res := readContent(svc, command.ActionGetSecret, c.namespace, c.name)
		if c.withheld && (res.Success || res.Code != command.CodeWithheld || strings.Contains(res.Output+res.Error, secretHolder)) {
			t.Errorf("%s/%s 不该给出内容：success=%v code=%q", c.namespace, c.name, res.Success, res.Code)
		}
		if !c.withheld && (!res.Success || !strings.Contains(res.Output, secretHolder)) {
			t.Errorf("%s/%s 应照常给出：code=%q err=%s", c.namespace, c.name, res.Code, res.Error)
		}
	}
}

// 在 Station 自己的命名空间里一个自己的 Pod 都认不出来（凭据不是经环境变量给的）：整个命名空间都不给看
func TestReadSecret_UnrecognizedStationNamespaceIsWithheld(t *testing.T) {
	cs := fake.NewSimpleClientset(
		podWith("station", "station-0", corev1.PodSpec{Containers: []corev1.Container{{Name: "station"}}}),
		secretOf("station", "spare", corev1.SecretTypeOpaque, "x"), secretOf("shop", "db", corev1.SecretTypeOpaque, "password"))
	if res := readContent(readerFor(cs, "station"), command.ActionGetSecret, "station", "spare"); res.Success || res.Code != command.CodeWithheld {
		t.Errorf("认不出时应不给看：%+v", res)
	}
	if res := readContent(readerFor(cs, "station"), command.ActionGetSecret, "shop", "db"); !res.Success {
		t.Errorf("别的命名空间照常：%s", res.Error)
	}
}

// 判断要读的 Pod 读不到：不给看，报的是读不到的原因
func TestReadSecret_PodsUnreadable(t *testing.T) {
	cs := fake.NewSimpleClientset(platformObjects()...)
	cs.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("no"))
	})
	if res := readContent(readerFor(cs, "station"), command.ActionGetSecret, "shop", "db"); res.Success || res.Code != command.CodeForbidden || strings.Contains(res.Output, secretHolder) {
		t.Errorf("读不到 Pod 时不该给出内容：%+v", res)
	}
}

func TestReadConfigMap_OwnCredentialsAreWithheld(t *testing.T) {
	svc := readerFor(fake.NewSimpleClientset(platformObjects()...), "station")
	for name, withheld := range map[string]bool{"settings": false, "careless": true, "address": true} {
		res := readContent(svc, command.ActionGetConfigMap, "platform", name)
		if res.Success == withheld || withheld && (res.Code != command.CodeWithheld || strings.Contains(res.Output+res.Error, secretHolder)) {
			t.Errorf("%s：success=%v code=%q", name, res.Success, res.Code)
		}
	}
}
