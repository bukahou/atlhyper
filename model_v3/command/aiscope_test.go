package command

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/model_v3/testtools"

	logmodel "AtlHyper/model_v3/log"
)

// 日志：名单内的键留下，名单外的去掉并计数（属性与资源两处合计）；exception.message 与正文同截；再过一遍不变（幂等）
func TestNarrowLogEntryForAI(t *testing.T) {
	e := &logmodel.Entry{
		Body: "payment call failed",
		Attributes: map[string]string{
			"http.request.method":               "POST",
			"http.route":                        "/api/pay",
			"http.response.status_code":         "503",
			"url.full":                          "https://api.example.com/pay?card=0000",
			"http.request.header.authorization": "Bearer xxxxxxxx",
			"db.query.text":                     "SELECT * FROM users WHERE email = 'a@example.com'",
			"exception.message":                 strings.Repeat("长", 300),
			"exception.stacktrace":              "at main.go:1",
		},
		Resource: map[string]string{
			"service.name":       "checkout",
			"k8s.namespace.name": "shop",
			"k8s.pod.name":       "checkout-7d9f-abcde",
			"host.name":          "node-1",
		},
	}
	dropped := NarrowLogEntryForAI(e)
	if dropped != 5 {
		t.Errorf("去掉 %d 个，应为 5（url.full、请求头、SQL、堆栈、host.name）", dropped)
	}
	for _, k := range []string{"url.full", "http.request.header.authorization", "db.query.text", "exception.stacktrace"} {
		if _, ok := e.Attributes[k]; ok {
			t.Errorf("名单外的 %s 还在", k)
		}
	}
	if _, ok := e.Resource["host.name"]; ok {
		t.Error("名单外的资源属性 host.name 还在")
	}
	for _, k := range []string{"http.request.method", "http.route", "http.response.status_code"} {
		if _, ok := e.Attributes[k]; !ok {
			t.Errorf("名单内的 %s 被去掉了", k)
		}
	}
	if n := len([]rune(e.Attributes["exception.message"])); n > AILogTextRunes+1 {
		t.Errorf("exception.message 没截：%d 字", n)
	}
	if e.Body != "payment call failed" {
		t.Errorf("正文 %q", e.Body)
	}
	if again := NarrowLogEntryForAI(e); again != 0 {
		t.Errorf("再过一遍去掉 %d", again)
	}
}

// 整个查询结果（Master 再收窄用）：逐条收窄，合计去掉的个数；不是日志结果的 JSON 报错
func TestNarrowLogResultForAI(t *testing.T) {
	raw, _ := json.Marshal(logmodel.QueryResult{Total: 2, Logs: []logmodel.Entry{
		{Body: "a", Attributes: map[string]string{"user.email": "a@example.com", "http.route": "/x"}},
		{Body: "b", Resource: map[string]string{"service.name": "web", "process.command_line": "web --password=xxxxxxxx"}},
	}})
	out, dropped, err := NarrowLogResultForAI(raw)
	if err != nil || dropped != 2 {
		t.Fatalf("dropped=%d err=%v", dropped, err)
	}
	if strings.Contains(string(out), "a@example.com") || strings.Contains(string(out), "xxxxxxxx") {
		t.Errorf("名单外的值还在：%s", out)
	}
	if again, n, err := NarrowLogResultForAI(out); err != nil || n != 0 || string(again) != string(out) {
		t.Errorf("再收窄一遍应不变：n=%d err=%v", n, err)
	}
	if !strings.Contains(string(out), `"droppedAttributes":1`) {
		t.Errorf("每条要带去掉的个数：%s", out)
	}
	// 执行方用的那一个：与再收窄的结果同形
	res := &logmodel.QueryResult{Total: 1, Logs: []logmodel.Entry{{Body: "c", Attributes: map[string]string{"user.id": "1", "http.route": "/y"}}}}
	ai, n := NarrowLogsForAI(res)
	if n != 1 || ai.Logs[0].DroppedAttributes != 1 || ai.Total != 1 {
		t.Errorf("NarrowLogsForAI：%d %+v", n, ai)
	}
	if _, _, err := NarrowLogResultForAI([]byte(`not json`)); err == nil {
		t.Error("不是 JSON 应报错（⛔ 原样放行）")
	}
}

const podJSON = `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web-1","namespace":"shop",
 "annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{\"spec\":{}}","team":"pay"},
 "managedFields":[{"manager":"kubectl"}]},
 "spec":{"containers":[{"name":"web","env":[{"name":"LOG_LEVEL","value":"debug"}]}]},
 "status":{"containerStatuses":[{"name":"web","state":{"running":{}},"lastState":{"terminated":{"exitCode":1,"reason":"Error","message":"tail of the log xxxxxxxx"}}}],
  "initContainerStatuses":[{"name":"init","state":{"terminated":{"exitCode":0,"reason":"Completed","message":"init done xxxxxxxx"}}}]}}`

// 对象：去掉 last-applied 注解、各容器 state / lastState 的终止信息文字、managedFields；原因与退出码、env 照留；再过一遍不变
func TestNarrowObjectForAI(t *testing.T) {
	out, fields, err := NarrowObjectForAI([]byte(podJSON))
	if err != nil {
		t.Fatal(err)
	}
	if fields != 3 {
		t.Errorf("去掉 %d 个字段，应为 3（注解 1、终止信息 2）", fields)
	}
	s := string(out)
	for _, gone := range []string{"last-applied-configuration", "xxxxxxxx", "managedFields"} {
		if strings.Contains(s, gone) {
			t.Errorf("%s 还在：%s", gone, s)
		}
	}
	for _, kept := range []string{`"reason":"Error"`, `"exitCode":1`, `"LOG_LEVEL"`, `"team":"pay"`, `"Completed"`} {
		if !strings.Contains(s, kept) {
			t.Errorf("%s 不该去掉：%s", kept, s)
		}
	}
	again, n, err := NarrowObjectForAI(out)
	if err != nil || n != 0 || string(again) != s {
		t.Errorf("再收窄一遍应不变：n=%d err=%v", n, err)
	}
	deploy := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{}"}},"spec":{}}`
	if _, n, err := NarrowObjectForAI([]byte(deploy)); err != nil || n != 1 {
		t.Errorf("Deployment：n=%d err=%v", n, err)
	}
	for _, bad := range []string{`not json`, `[1,2]`, `{"metadata":{}}`} {
		if _, _, err := NarrowObjectForAI([]byte(bad)); err == nil {
			t.Errorf("%q 不是 K8s 对象，应报错（⛔ 原样放行）", bad)
		}
	}
}

// 列表（list / get_events 不带命名空间时）：系统命名空间的行去掉并计数；集群级对象（没有命名空间）照留
func TestFilterSystemNamespaceItems(t *testing.T) {
	raw := `{"kind":"PodList","items":[
	 {"metadata":{"name":"coredns-1","namespace":"kube-system"}},
	 {"metadata":{"name":"web-1","namespace":"shop"}},
	 {"metadata":{"name":"lease","namespace":"kube-node-lease"}},
	 {"metadata":{"name":"node-1"}}]}`
	out, rows, err := FilterSystemNamespaceItems([]byte(raw))
	if err != nil || rows != 2 {
		t.Fatalf("rows=%d err=%v", rows, err)
	}
	if strings.Contains(string(out), "coredns") || strings.Contains(string(out), "lease") || !strings.Contains(string(out), "web-1") || !strings.Contains(string(out), "node-1") {
		t.Errorf("结果：%s", out)
	}
	if _, n, _ := FilterSystemNamespaceItems(out); n != 0 {
		t.Errorf("再过一遍去掉 %d 行", n)
	}
	if _, _, err := FilterSystemNamespaceItems([]byte(`{"kind":"Pod"}`)); err == nil {
		t.Error("没有 items 的不是列表，应报错")
	}
}

func TestIsAISystemNamespace(t *testing.T) {
	for ns, want := range map[string]bool{"kube-system": true, "kube-public": true, "kube-node-lease": true, "shop": false, "": false, "kube-systems": false} {
		if got := IsAISystemNamespace(ns); got != want {
			t.Errorf("%q：%v", ns, got)
		}
	}
}

func TestNarrowingAdd(t *testing.T) {
	n := Narrowing{Attributes: 1}.Add(Narrowing{Fields: 2, Rows: 3})
	if n != (Narrowing{Attributes: 1, Fields: 2, Rows: 3}) || n.IsZero() || !(Narrowing{}).IsZero() {
		t.Errorf("%+v", n)
	}
}

// 名单里的命名空间与事件来源：列表里的行、命名空间列表里的那一项、关联对象在名单里或来源命中的事件都去掉；
// 同一命名空间里的普通事件（阳性对照）与名单外的照留；空名单只去系统命名空间
func TestFilterAIItemsHidesTestTools(t *testing.T) {
	hidden := testtools.List{Namespaces: testtools.Namespaces{"example-testing"}, EventAPIPrefixes: testtools.EventAPIPrefixes{"testing.example.com/"}}
	pods := `{"kind":"PodList","items":[{"metadata":{"namespace":"shop","name":"a"}},{"metadata":{"namespace":"example-testing","name":"b"}}]}`
	out, rows, err := FilterAIItems([]byte(pods), hidden)
	if err != nil || rows != 1 || strings.Contains(string(out), "example-testing") || !strings.Contains(string(out), `"a"`) {
		t.Fatalf("Pod 列表：rows=%d err=%v %s", rows, err, out)
	}
	nsList := `{"kind":"NamespaceList","items":[{"metadata":{"name":"shop"}},{"metadata":{"name":"example-testing"}}]}`
	if out, rows, _ := FilterAIItems([]byte(nsList), hidden); rows != 1 || strings.Contains(string(out), "example-testing") {
		t.Fatalf("命名空间列表：rows=%d %s", rows, out)
	}
	events := `{"kind":"EventList","items":[
		{"metadata":{"namespace":"shop","name":"e1"},"involvedObject":{"kind":"Pod","namespace":"shop","name":"web","apiVersion":"v1"},"reason":"BackOff"},
		{"metadata":{"namespace":"shop","name":"e2"},"involvedObject":{"kind":"PodFault","namespace":"shop","name":"f","apiVersion":"testing.example.com/v1alpha1"},"reason":"Applied"},
		{"metadata":{"namespace":"shop","name":"e3"},"involvedObject":{"kind":"Pod","namespace":"example-testing","name":"g","apiVersion":"v1"}}]}`
	out, rows, err = FilterAIItems([]byte(events), hidden)
	if err != nil || rows != 2 || !strings.Contains(string(out), `"e1"`) || strings.Contains(string(out), "e2") || strings.Contains(string(out), "e3") {
		t.Fatalf("事件：rows=%d err=%v %s", rows, err, out)
	}
	// 空名单：与原来只去系统命名空间一样
	if _, rows, _ := FilterAIItems([]byte(events), testtools.List{}); rows != 0 {
		t.Fatalf("空名单不应去掉任何行：%d", rows)
	}
	if _, rows, _ := FilterAIItems([]byte(pods), testtools.List{}); rows != 0 {
		t.Fatalf("空名单不应去掉任何行：%d", rows)
	}
}

// 名单里的注解前缀：对象与列表里每个 annotations 去掉命中的键（计入 Fields），不命中的照留；容器镜像照常（那是看得到的故障形态）；
// 名单里没有注解前缀时原样（阳性对照）；不是 JSON 的报错（失败即关）
func TestDropHiddenAnnotations(t *testing.T) {
	hidden := testtools.List{AnnotationPrefixes: testtools.AnnotationPrefixes{"testing.example.com/"}}
	pod := `{"kind":"Pod","metadata":{"name":"web","namespace":"shop","annotations":{"testing.example.com/exp-1-pod-failure-web-normal-image":"registry.example.com/web:1.0","example.com/keep":"k"}},
		"spec":{"containers":[{"name":"web","image":"registry.example.com/pause:3"}]}}`
	out, n, err := DropHiddenAnnotations([]byte(pod), hidden)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if s := string(out); strings.Contains(s, "normal-image") || !strings.Contains(s, "example.com/keep") || !strings.Contains(s, "pause:3") {
		t.Fatalf("对象：%s", s)
	}
	list := `{"kind":"PodList","items":[{"metadata":{"name":"a","annotations":{"testing.example.com/x":"1"}}},{"metadata":{"name":"b","annotations":{"example.com/keep":"k"}}}]}`
	out, n, err = DropHiddenAnnotations([]byte(list), hidden)
	if err != nil || n != 1 || strings.Contains(string(out), "testing.example.com/x") || strings.Contains(string(out), `"annotations":{}`) || !strings.Contains(string(out), "example.com/keep") {
		t.Fatalf("列表：n=%d err=%v %s", n, err, out)
	}
	// 阳性对照：名单里没有注解前缀时原样
	if out, n, err := DropHiddenAnnotations([]byte(pod), testtools.List{Namespaces: testtools.Namespaces{"example-testing"}}); err != nil || n != 0 || string(out) != pod {
		t.Fatalf("没有注解前缀时应原样：n=%d err=%v", n, err)
	}
	// 再过一遍不变（幂等）
	if again, n, _ := DropHiddenAnnotations(out, hidden); n != 0 || string(again) != string(out) {
		t.Fatalf("幂等：%d", n)
	}
	if _, _, err := DropHiddenAnnotations([]byte("NAME READY"), hidden); err == nil {
		t.Fatal("不是 JSON 应报错")
	}
}
