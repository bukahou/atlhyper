package k8s

import (
	"slices"
	"testing"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// 每个管理者管着的字段里，只挑会被方案改的几种报上去：副本数（scale 子资源写的也算）、镜像、资源量、写指令的标记；认不出的格式不报、不出错
func TestWorkloadManagersOf_Fields(t *testing.T) {
	entry := func(manager, sub, raw string) metav1.ManagedFieldsEntry {
		return metav1.ManagedFieldsEntry{Manager: manager, Operation: metav1.ManagedFieldsOperationUpdate, Subresource: sub, FieldsType: "FieldsV1", FieldsV1: &metav1.FieldsV1{Raw: []byte(raw)}}
	}
	d := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{ManagedFields: []metav1.ManagedFieldsEntry{
		entry("agent", "", `{"f:metadata":{"f:annotations":{"f:atlhyper.io/command-id":{},"f:other":{}}},"f:spec":{"f:template":{"f:spec":{"f:containers":{"k:{\"name\":\"app\"}":{".":{},"f:name":{},"f:image":{},"f:resources":{"f:limits":{"f:memory":{}},"f:requests":{"f:cpu":{},"f:memory":{}}}}}}}}}`),
		entry("kube-controller-manager", "scale", `{"f:spec":{"f:replicas":{}}}`),
		entry("kubectl-annotate", "", `{"f:metadata":{"f:annotations":{"f:note":{}}}}`),
		entry("odd", "", `{"f:spec":{"f:template":{"f:spec":{"f:containers":{"k:[1]":{"f:image":{}},"f:x":"y"}}}}}`),
		entry("broken", "", `not json`),
	}}}
	got := map[string][]string{}
	for _, m := range ConvertDeployment(d).FieldManagers {
		got[m.Manager] = m.Fields
	}
	want := map[string][]string{
		"agent": {cluster.FieldAnnotation(command.AnnotationCommandID), cluster.FieldImage("app"), cluster.FieldResource("app", "limits", "memory"),
			cluster.FieldResource("app", "requests", "cpu"), cluster.FieldResource("app", "requests", "memory")},
		"kube-controller-manager": {cluster.FieldReplicas},
		"kubectl-annotate":        nil, "odd": nil, "broken": nil,
	}
	for m, fields := range want {
		slices.Sort(fields)
		if !slices.Equal(got[m], fields) {
			t.Errorf("%s：%v，期望 %v", m, got[m], fields)
		}
	}
}
