package k8s

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/command"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// noGuard 不带指令号：只看写了什么字段
var noGuard command.WriteGuard

func podTemplate(container string) corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: container, Image: "app:v1"}}}}
}

// 换镜像、改资源、重启对三种工作负载都改到对应的对象上；容器不在、类型不认识时不发 patch
func TestWorkloadWrites(t *testing.T) {
	ctx := context.Background()
	cs := fake.NewSimpleClientset(
		&appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "data"}, Spec: appsv1.StatefulSetSpec{Template: podTemplate("pg")}},
		&appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "ops"}, Spec: appsv1.DaemonSetSpec{Template: podTemplate("agent")}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop"}, Spec: appsv1.DeploymentSpec{Template: podTemplate("app")}},
	)
	c := &Client{clientset: cs}

	if err := c.UpdateWorkloadImage(ctx, "StatefulSet", "data", "db", "pg", "postgres:16", noGuard); err != nil {
		t.Fatal(err)
	}
	ss, _ := cs.AppsV1().StatefulSets("data").Get(ctx, "db", metav1.GetOptions{})
	if got := ss.Spec.Template.Spec.Containers; len(got) != 1 || got[0].Image != "postgres:16" {
		t.Errorf("StatefulSet 换镜像：%+v", got)
	}

	if err := c.SetWorkloadResources(ctx, "DaemonSet", "ops", "agent", "agent", map[string]string{"memory": "256Mi"}, nil, noGuard); err != nil {
		t.Fatal(err)
	}
	ds, _ := cs.AppsV1().DaemonSets("ops").Get(ctx, "agent", metav1.GetOptions{})
	if q := ds.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceMemory]; q.Cmp(resource.MustParse("256Mi")) != 0 {
		t.Errorf("DaemonSet 改资源：%v", ds.Spec.Template.Spec.Containers[0].Resources)
	}

	if err := c.RestartWorkload(ctx, "DaemonSet", "ops", "agent", noGuard); err != nil {
		t.Fatal(err)
	}
	ds, _ = cs.AppsV1().DaemonSets("ops").Get(ctx, "agent", metav1.GetOptions{})
	if ds.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] == "" {
		t.Errorf("DaemonSet 重启要改模板的注解：%v", ds.Spec.Template.Annotations)
	}

	// 只改申请时按容器现在的上限核对：上限 256Mi（上一步没改上限，这里先设一个），申请改成 1Gi 要拒绝、不发 patch
	if err := c.SetWorkloadResources(ctx, "DaemonSet", "ops", "agent", "agent", nil, map[string]string{"memory": "256Mi"}, noGuard); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWorkloadResources(ctx, "DaemonSet", "ops", "agent", "agent", map[string]string{"memory": "1Gi"}, nil, noGuard); err == nil {
		t.Error("改完上限低于申请要拒绝")
	}
	ds, _ = cs.AppsV1().DaemonSets("ops").Get(ctx, "agent", metav1.GetOptions{})
	if q := ds.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceMemory]; q.Cmp(resource.MustParse("256Mi")) != 0 {
		t.Errorf("拒绝时不改：%v", ds.Spec.Template.Spec.Containers[0].Resources)
	}

	if err := c.UpdateWorkloadImage(ctx, "StatefulSet", "data", "db", "sidecar", "x:1", noGuard); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("容器不在时不改（strategic merge 会新加一个容器）：%v", err)
	}
	ss, _ = cs.AppsV1().StatefulSets("data").Get(ctx, "db", metav1.GetOptions{})
	if len(ss.Spec.Template.Spec.Containers) != 1 {
		t.Errorf("没有多出容器：%+v", ss.Spec.Template.Spec.Containers)
	}
	for name, err := range map[string]error{
		"不认识的类型":       c.RestartWorkload(ctx, "ReplicaSet", "shop", "web-1", noGuard),
		"DaemonSet 扩缩": c.ScaleWorkload(ctx, "DaemonSet", "ops", "agent", 2, noGuard),
	} {
		if err == nil {
			t.Errorf("%s 应报错", name)
		}
	}
}

// 写动作只发改动的那几个字段：改资源 / 换镜像 / 重启是 strategic merge patch，只带容器名与改的项（或重启注解）；
// 调副本数只改 spec.replicas；⛔ 不对整个对象做 update（那样字段管理里会记成整份对象，Argo 同步删不掉 git 里删掉的字段）
func TestWorkloadWrites_PatchOnlyChangedFields(t *testing.T) {
	ctx := context.Background()
	deploy := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop"}, Spec: appsv1.DeploymentSpec{Template: podTemplate("app")}}
	deploy.Spec.Template.Spec.Containers[0].Command = []string{"sh", "-c", "sleep 20"}
	deploy.Spec.Template.Spec.Containers[0].Resources.Requests = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("16Mi")}
	deploy.Spec.Template.Spec.Containers[0].Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("16Mi")}
	cs := fake.NewSimpleClientset(deploy)
	c := &Client{clientset: cs}

	if err := c.SetWorkloadResources(ctx, "Deployment", "shop", "web", "app", map[string]string{"memory": "32Mi"}, map[string]string{"memory": "64Mi"}, noGuard); err != nil {
		t.Fatal(err)
	}
	// 改回去：同一个写法，只带原值
	if err := c.SetWorkloadResources(ctx, "Deployment", "shop", "web", "app", map[string]string{"memory": "16Mi"}, map[string]string{"memory": "16Mi"}, noGuard); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateWorkloadImage(ctx, "Deployment", "shop", "web", "app", "app:v2", noGuard); err != nil {
		t.Fatal(err)
	}
	if err := c.RestartWorkload(ctx, "Deployment", "shop", "web", noGuard); err != nil {
		t.Fatal(err)
	}
	if err := c.ScaleWorkload(ctx, "Deployment", "shop", "web", 3, noGuard); err != nil {
		t.Fatal(err)
	}

	var patches []string
	for _, a := range cs.Actions() {
		switch a.GetVerb() {
		case "patch":
			p := a.(k8stesting.PatchAction)
			if p.GetPatchType() != types.StrategicMergePatchType {
				t.Errorf("patch 类型：%s", p.GetPatchType())
			}
			patches = append(patches, string(p.GetPatch()))
		case "update", "create", "apply":
			t.Errorf("不该对整个对象 %s：%s/%s", a.GetVerb(), a.GetResource().Resource, a.GetSubresource())
		}
	}
	want := []string{
		`{"spec":{"template":{"spec":{"containers":[{"name":"app","resources":{"limits":{"memory":"64Mi"},"requests":{"memory":"32Mi"}}}]}}}}`,
		`{"spec":{"template":{"spec":{"containers":[{"name":"app","resources":{"limits":{"memory":"16Mi"},"requests":{"memory":"16Mi"}}}]}}}}`,
		`{"spec":{"template":{"spec":{"containers":[{"image":"app:v2","name":"app"}]}}}}`,
	}
	if len(patches) != 5 {
		t.Fatalf("应有 5 个 patch：%v", patches)
	}
	for i, w := range want {
		if patches[i] != w {
			t.Errorf("第 %d 个 patch：\n got  %s\n want %s", i+1, patches[i], w)
		}
	}
	if !regexp.MustCompile(`^\{"spec":\{"template":\{"metadata":\{"annotations":\{"kubectl\.kubernetes\.io/restartedAt":"[^"]+"\}\}\}\}\}$`).MatchString(patches[3]) {
		t.Errorf("重启只改模板上的重启时刻注解：%s", patches[3])
	}
	if patches[4] != `{"spec":{"replicas":3}}` {
		t.Errorf("调副本数只改 spec.replicas：%s", patches[4])
	}
	got, _ := cs.AppsV1().Deployments("shop").Get(ctx, "web", metav1.GetOptions{})
	if cmd := got.Spec.Template.Spec.Containers[0].Command; len(cmd) != 3 {
		t.Errorf("没改的字段原样保留：%v", cmd)
	}
}

// sidecar 写在初始化容器里：照主容器的写法改会新加一个同名的主容器，⛔ 不能写；明说 sidecar 还不能在这里改，不说成「没有这个容器」
func TestWorkloadWrites_SidecarRefused(t *testing.T) {
	ctx := context.Background()
	always := corev1.ContainerRestartPolicyAlways
	tpl := podTemplate("app")
	tpl.Spec.InitContainers = []corev1.Container{{Name: "store", Image: "store:v1", RestartPolicy: &always}, {Name: "setup", Image: "setup:v1"}}
	cs := fake.NewSimpleClientset(&appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "data"}, Spec: appsv1.StatefulSetSpec{Template: tpl}})
	c := &Client{clientset: cs}
	for name, err := range map[string]error{
		"换镜像": c.UpdateWorkloadImage(ctx, "StatefulSet", "data", "db", "store", "store:v2", noGuard),
		"改资源": c.SetWorkloadResources(ctx, "StatefulSet", "data", "db", "store", nil, map[string]string{"memory": "8Gi"}, noGuard),
	} {
		if !errors.Is(err, sdk.ErrSidecarNotEditable) || !strings.Contains(err.Error(), "store") {
			t.Errorf("%s：%v", name, err)
		}
	}
	if err := c.UpdateWorkloadImage(ctx, "StatefulSet", "data", "db", "setup", "setup:v2", noGuard); err == nil || errors.Is(err, sdk.ErrSidecarNotEditable) {
		t.Errorf("普通的初始化容器不是 sidecar，照旧说没有这个容器：%v", err)
	}
	ss, _ := cs.AppsV1().StatefulSets("data").Get(ctx, "db", metav1.GetOptions{})
	if len(ss.Spec.Template.Spec.Containers) != 1 || ss.Spec.Template.Spec.InitContainers[0].Image != "store:v1" {
		t.Errorf("什么都没改：%+v", ss.Spec.Template.Spec)
	}
}
