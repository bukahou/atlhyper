package k8s

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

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

	if err := c.UpdateWorkloadImage(ctx, "StatefulSet", "data", "db", "pg", "postgres:16"); err != nil {
		t.Fatal(err)
	}
	ss, _ := cs.AppsV1().StatefulSets("data").Get(ctx, "db", metav1.GetOptions{})
	if got := ss.Spec.Template.Spec.Containers; len(got) != 1 || got[0].Image != "postgres:16" {
		t.Errorf("StatefulSet 换镜像：%+v", got)
	}

	if err := c.SetWorkloadResources(ctx, "DaemonSet", "ops", "agent", "agent", map[string]string{"memory": "256Mi"}, nil); err != nil {
		t.Fatal(err)
	}
	ds, _ := cs.AppsV1().DaemonSets("ops").Get(ctx, "agent", metav1.GetOptions{})
	if q := ds.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceMemory]; q.Cmp(resource.MustParse("256Mi")) != 0 {
		t.Errorf("DaemonSet 改资源：%v", ds.Spec.Template.Spec.Containers[0].Resources)
	}

	if err := c.RestartWorkload(ctx, "DaemonSet", "ops", "agent"); err != nil {
		t.Fatal(err)
	}
	ds, _ = cs.AppsV1().DaemonSets("ops").Get(ctx, "agent", metav1.GetOptions{})
	if ds.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] == "" {
		t.Errorf("DaemonSet 重启要改模板的注解：%v", ds.Spec.Template.Annotations)
	}

	// 只改申请时按容器现在的上限核对：上限 256Mi（上一步没改上限，这里先设一个），申请改成 1Gi 要拒绝、不发 patch
	if err := c.SetWorkloadResources(ctx, "DaemonSet", "ops", "agent", "agent", nil, map[string]string{"memory": "256Mi"}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWorkloadResources(ctx, "DaemonSet", "ops", "agent", "agent", map[string]string{"memory": "1Gi"}, nil); err == nil {
		t.Error("改完上限低于申请要拒绝")
	}
	ds, _ = cs.AppsV1().DaemonSets("ops").Get(ctx, "agent", metav1.GetOptions{})
	if q := ds.Spec.Template.Spec.Containers[0].Resources.Requests[corev1.ResourceMemory]; q.Cmp(resource.MustParse("256Mi")) != 0 {
		t.Errorf("拒绝时不改：%v", ds.Spec.Template.Spec.Containers[0].Resources)
	}

	if err := c.UpdateWorkloadImage(ctx, "StatefulSet", "data", "db", "sidecar", "x:1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("容器不在时不改（strategic merge 会新加一个容器）：%v", err)
	}
	ss, _ = cs.AppsV1().StatefulSets("data").Get(ctx, "db", metav1.GetOptions{})
	if len(ss.Spec.Template.Spec.Containers) != 1 {
		t.Errorf("没有多出容器：%+v", ss.Spec.Template.Spec.Containers)
	}
	for name, err := range map[string]error{
		"不认识的类型":       c.RestartWorkload(ctx, "ReplicaSet", "shop", "web-1"),
		"DaemonSet 扩缩": c.ScaleWorkload(ctx, "DaemonSet", "ops", "agent", 2),
	} {
		if err == nil {
			t.Errorf("%s 应报错", name)
		}
	}
}
