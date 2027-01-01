package k8s

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// 探针的端口写的是名字时换成容器声明的端口号；协议与探的别的地址也带上
func TestConvertProbe_Port(t *testing.T) {
	ports := []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}}
	http := convertProbe(&corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Port: intstr.FromString("http"), Scheme: "HTTPS", Host: "example.com"}}}, ports)
	if http.Port != 8080 || http.PortName != "http" || http.Scheme != "HTTPS" || http.Host != "example.com" {
		t.Errorf("%+v", http)
	}
	tcp := convertProbe(&corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(3306)}}}, ports)
	if tcp.Port != 3306 || tcp.PortName != "" {
		t.Errorf("%+v", tcp)
	}
	if missing := convertProbe(&corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromString("db")}}}, ports); missing.Port != 0 || missing.PortName != "db" {
		t.Errorf("名字找不到时：%+v", missing)
	}
}
