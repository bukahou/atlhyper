package k8s

import (
	"errors"
	"testing"

	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/model_v3/command"

	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

const (
	imageBefore = "example.com/app:v1"
	imageAfter  = "example.com/other:v2"
)

func deploymentOf(namespace, name string, spec corev1.PodSpec) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}, Spec: appsv1.DeploymentSpec{Replicas: new(int32(1)), Template: corev1.PodTemplateSpec{Spec: spec}}}
}

func statefulSetOf(namespace, name string, spec corev1.PodSpec) *appsv1.StatefulSet {
	return &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}, Spec: appsv1.StatefulSetSpec{Replicas: new(int32(1)), Template: corev1.PodTemplateSpec{Spec: spec}}}
}

func daemonSetOf(namespace, name string, spec corev1.PodSpec) *appsv1.DaemonSet {
	return &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}, Spec: appsv1.DaemonSetSpec{Template: corev1.PodTemplateSpec{Spec: spec}}}
}

// mainContainer 主容器叫 main，从这些地方读环境变量
func mainContainer(env []corev1.EnvVar, from ...corev1.EnvFromSource) corev1.Container {
	return corev1.Container{Name: "main", Image: imageBefore, Env: env, EnvFrom: from}
}

// ownWorkloadObjects 两套 AtlHyper（一套装在 platform，另一套的主控在 elsewhere，凭据整份引入），旁边有别的应用。名字都不是默认的
func ownWorkloadObjects() []runtime.Object {
	nodeAgent := corev1.PodSpec{
		InitContainers: []corev1.Container{{Name: "render", Image: imageBefore, Env: []corev1.EnvVar{{Name: "AGENT_STATION_URL", Value: "http://station.example.com:4318"}}}},
		Containers:     []corev1.Container{mainContainer(nil)}, // 官方的采集器，自己的变量都在初始化容器上
	}
	return []runtime.Object{
		deploymentOf("platform", "ops", corev1.PodSpec{Containers: []corev1.Container{mainContainer([]corev1.EnvVar{envFromKey("MASTER_JWT_SECRET", "one", "signing")})}}),
		statefulSetOf("platform", "store", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil), {Name: "shell", Image: imageBefore, Env: []corev1.EnvVar{envFromKey("AGENT_MASTER_TOKEN", "one", "t")}}}}),
		daemonSetOf("platform", "node", nodeAgent),
		deploymentOf("platform", "grafana", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil)}}),
		deploymentOf("elsewhere", "ops", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil, wholeSecret("whole", ""))}}),
		deploymentOf("shop", "checkout", corev1.PodSpec{Containers: []corev1.Container{mainContainer([]corev1.EnvVar{envFromKey("DB_PASSWORD", "db", "password")}, wholeSecret("gone", ""))}}),
		statefulSetOf("shop", "db", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil)}}),
		daemonSetOf("shop", "logs", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil)}}),
		podWith("platform", "ops-1", corev1.PodSpec{Containers: []corev1.Container{mainContainer([]corev1.EnvVar{envFromKey("MASTER_JWT_SECRET", "one", "signing")})}}),
		secretOf("elsewhere", "whole", corev1.SecretTypeOpaque, "MASTER_ENCRYPTION_KEY"),
	}
}

// order 直接交给 Station 的一条写指令（不经主控）
func order(svc service.CommandService, action, kind, namespace, name string) *command.Result {
	cmd := &command.Command{ID: "w", ClusterID: "c1", Action: action, Source: command.SourceWeb, Kind: kind, Namespace: namespace, Name: name}
	switch action {
	case command.ActionScale:
		cmd.Params = map[string]any{"replicas": 2}
	case command.ActionUpdateImage:
		cmd.Params = map[string]any{"container": "main", "image": imageAfter}
	case command.ActionSetResources:
		cmd.Params = map[string]any{"container": "main", "limits": map[string]any{"memory": "1Gi"}}
	}
	return svc.Execute(context.Background(), cmd)
}

// writes 发到集群的写请求有几个
func writes(cs *fake.Clientset) int {
	n := 0
	for _, a := range cs.Actions() {
		if v := a.GetVerb(); v == "patch" || v == "update" || v == "delete" || v == "create" {
			n++
		}
	}
	return n
}

// 不经主控、直接交给 Station 的也一样：AtlHyper 自己的工作负载不换镜像、不改副本数；别的应用照做
func TestExecute_OwnWorkloadKeepsItsProgram(t *testing.T) {
	const image, scale = command.ActionUpdateImage, command.ActionScale
	for _, c := range []struct {
		action, kind, namespace, name string
		refused                       bool
	}{
		{image, "Deployment", "platform", "ops", true},
		{scale, "Deployment", "platform", "ops", true},
		{image, "StatefulSet", "platform", "store", true}, // 换的是同一个 Pod 里别的容器，也不行
		{scale, "StatefulSet", "platform", "store", true},
		{image, "DaemonSet", "platform", "node", true},
		{image, "Deployment", "elsewhere", "ops", true}, // 另一套的，凭据整份引入
		{scale, "Deployment", "elsewhere", "ops", true},
		{image, "Deployment", "platform", "grafana", false}, // 同一个命名空间里别的应用
		{image, "Deployment", "shop", "checkout", false},
		{scale, "Deployment", "shop", "checkout", false},
		{scale, "StatefulSet", "shop", "db", false},
		{image, "DaemonSet", "shop", "logs", false},
	} {
		cs := fake.NewSimpleClientset(ownWorkloadObjects()...)
		res := order(readerFor(cs, "platform"), c.action, c.kind, c.namespace, c.name)
		label := c.action + " " + c.kind + " " + c.namespace + "/" + c.name
		if c.refused && (res.Success || res.Code != command.CodeOwnWorkload || writes(cs) != 0) {
			t.Errorf("%s：不该执行：success=%v code=%q 写了 %d 次", label, res.Success, res.Code, writes(cs))
		}
		if !c.refused && (!res.Success || writes(cs) == 0) {
			t.Errorf("%s：应照常执行：code=%q err=%s", label, res.Code, res.Error)
		}
	}
}

// 换不掉程序的照做：重启、改资源、删 Pod。每种写动作都要在这里说清做不做，新加的写动作不列进来就过不了
func TestExecute_OwnWorkloadOtherWrites(t *testing.T) {
	refused := map[string]bool{
		command.ActionUpdateImage: true, command.ActionScale: true,
		command.ActionRestart: false, command.ActionSetResources: false,
		command.ActionDelete: false, // 只能删 Pod：控制器按原来的模板再建
		command.ActionCordon: false, command.ActionUncordon: false,
	}
	for _, action := range command.WriteActions() {
		want, listed := refused[action]
		if !listed || command.RefusedOnOwnWorkload(action) != want {
			t.Errorf("%s：列了 = %v，要拦 = %v，现在 = %v", action, listed, want, command.RefusedOnOwnWorkload(action))
		}
	}
	for _, c := range []struct{ action, kind, name string }{{command.ActionRestart, "Deployment", "ops"}, {command.ActionSetResources, "Deployment", "ops"}, {command.ActionDelete, "Pod", "ops-1"}} {
		cs := fake.NewSimpleClientset(ownWorkloadObjects()...)
		if res := order(readerFor(cs, "platform"), c.action, c.kind, "platform", c.name); !res.Success {
			t.Errorf("%s：应照常执行：code=%q err=%s", c.action, res.Code, res.Error)
		}
	}
}

// Station 自己的命名空间里一个自己的都认不出来：说明认的办法不管用，整个命名空间都不改
func TestExecute_UnrecognizedStationNamespaceKeepsPrograms(t *testing.T) {
	cs := fake.NewSimpleClientset(deploymentOf("platform", "ops", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil)}}),
		deploymentOf("shop", "checkout", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil)}}))
	if res := order(readerFor(cs, "platform"), command.ActionUpdateImage, "Deployment", "platform", "ops"); res.Success || res.Code != command.CodeOwnWorkload {
		t.Errorf("认不出时应不改：%+v", res)
	}
	if res := order(readerFor(cs, "platform"), command.ActionUpdateImage, "Deployment", "shop", "checkout"); !res.Success {
		t.Errorf("别的命名空间照常：%s", res.Error)
	}
}

// 整份引入的 Secret 读不到，判断不了：没给 Station 读 Secret 的权限时，别的命名空间照做（那里只差这一种写法认不出），
// 自己的命名空间不改；别的原因读不到时都不改
func TestExecute_OwnershipUnreadable(t *testing.T) {
	unreadable := func(err error) *fake.Clientset {
		cs := fake.NewSimpleClientset(append(ownWorkloadObjects(),
			deploymentOf("shop", "cart", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil, wholeSecret("settings", ""))}}),
			deploymentOf("platform", "extra", corev1.PodSpec{Containers: []corev1.Container{mainContainer(nil, wholeSecret("settings", ""))}}))...)
		cs.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, err })
		return cs
	}
	forbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "settings", errors.New("no"))
	for _, c := range []struct {
		name, namespace, workload string
		err                       error
		done                      bool
		code                      string
	}{
		{"没有权限，别处", "shop", "cart", forbidden, true, ""},
		{"没有权限，自己的命名空间", "platform", "extra", forbidden, false, command.CodeForbidden},
		{"一时读不到", "shop", "cart", apierrors.NewServiceUnavailable("x"), false, command.CodeFailed},
	} {
		cs := unreadable(c.err)
		res := order(readerFor(cs, "platform"), command.ActionUpdateImage, "Deployment", c.namespace, c.workload)
		if res.Success != c.done || res.Code != c.code || (writes(cs) > 0) != c.done {
			t.Errorf("%s：success=%v code=%q 写了 %d 次 err=%s", c.name, res.Success, res.Code, writes(cs), res.Error)
		}
	}
}
