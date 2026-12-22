package k8s

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"
)

// 三种工作负载的摘要带对象的 UID（主控据此认同名删掉重建的是不是同一个对象）
func TestConvertWorkloads_CarryUID(t *testing.T) {
	d := ConvertDeployment(makeK8sDeployment("web", "shop", 2, func(d *appsv1.Deployment) { d.UID = types.UID("00000000-0000-0000-0000-000000000001") }))
	s := ConvertStatefulSet(makeK8sStatefulSet("db", "shop", 1, func(s *appsv1.StatefulSet) { s.UID = types.UID("00000000-0000-0000-0000-000000000002") }))
	ds := ConvertDaemonSet(makeK8sDaemonSet("agent", "ops", func(d *appsv1.DaemonSet) { d.UID = types.UID("00000000-0000-0000-0000-000000000003") }))
	if d.Summary.UID != "00000000-0000-0000-0000-000000000001" || s.Summary.UID != "00000000-0000-0000-0000-000000000002" || ds.Summary.UID != "00000000-0000-0000-0000-000000000003" {
		t.Fatalf("摘要带 UID：%q %q %q", d.Summary.UID, s.Summary.UID, ds.Summary.UID)
	}
}

// 三种工作负载的摘要带 generation（主控下发写指令时据此填期望，Agent 写之前比对）
func TestConvertWorkloads_CarryGeneration(t *testing.T) {
	d := ConvertDeployment(makeK8sDeployment("web", "shop", 2, func(d *appsv1.Deployment) { d.Generation = 7 }))
	s := ConvertStatefulSet(makeK8sStatefulSet("db", "shop", 1, func(s *appsv1.StatefulSet) { s.Generation = 8 }))
	ds := ConvertDaemonSet(makeK8sDaemonSet("agent", "ops", func(d *appsv1.DaemonSet) { d.Generation = 9 }))
	if d.Summary.Generation != 7 || s.Summary.Generation != 8 || ds.Summary.Generation != 9 {
		t.Fatalf("摘要带 generation：%d %d %d", d.Summary.Generation, s.Summary.Generation, ds.Summary.Generation)
	}
}
