package command

import (
	"reflect"
	"testing"
)

// 一次列全：容器、每个资源项各报各的（顺序固定：requests 在前、limits 在后，项按名字排）
func TestSetResourcesParams_ProblemsListsAll(t *testing.T) {
	p := SetResourcesParams{
		Requests: map[string]string{"memory": "64 Mi", "cpu": ""},
		Limits:   map[string]string{"memory": "64MiB", "gpu": "1", "cpu": "0"},
	}
	type row struct{ Field, Code, Key, Value string }
	var got []row
	for _, pr := range p.Problems() {
		if pr.Err == nil {
			t.Errorf("%s：要带原来的说明", pr.Field)
		}
		got = append(got, row{pr.Field, pr.Code, pr.Key, pr.Value})
	}
	want := []row{
		{"container", ProblemRequired, "", ""},
		{"requests.cpu", ProblemInvalidQuantity, "cpu", ""},
		{"requests.memory", ProblemInvalidQuantity, "memory", "64 Mi"},
		{"limits.cpu", ProblemNotPositive, "cpu", "0"},
		{"limits.gpu", ProblemUnknownResource, "gpu", "1"},
		{"limits.memory", ProblemInvalidQuantity, "memory", "64MiB"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("各处：\n got %+v\nwant %+v", got, want)
	}

	below := SetResourcesParams{Container: "app", Requests: map[string]string{"memory": "128Mi", "cpu": "1"}, Limits: map[string]string{"memory": "64Mi", "cpu": "500m"}}
	got = nil
	for _, pr := range below.Problems() {
		got = append(got, row{pr.Field, pr.Code, pr.Key, pr.Value})
	}
	want = []row{{"limits.cpu", ProblemLimitBelowRequest, "cpu", "500m"}, {"limits.memory", ProblemLimitBelowRequest, "memory", "64Mi"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("上限低于申请：\n got %+v\nwant %+v", got, want)
	}
	if ps := (SetResourcesParams{Container: "app", Limits: map[string]string{"memory": "64Mi"}}).Problems(); len(ps) != 0 {
		t.Errorf("合格的不报：%+v", ps)
	}
}

func TestOtherParams_Problems(t *testing.T) {
	codes := func(ps []Problem) (out []string) {
		for _, p := range ps {
			out = append(out, p.Field+":"+p.Code+":"+p.Value)
		}
		return out
	}
	for name, c := range map[string]struct {
		got  []Problem
		want []string
	}{
		"缺副本数":     {ScaleParams{}.Problems(), []string{"replicas:required:"}},
		"副本数超出范围":  {ScaleParams{Replicas: int32Ptr(101)}.Problems(), []string{"replicas:out_of_range:101"}},
		"换镜像两处都不对": {UpdateImageParams{Container: "Web_1", Image: "nginx latest"}.Problems(), []string{"container:invalid_name:Web_1", "image:invalid_image:nginx latest"}},
		"换镜像都没写":   {UpdateImageParams{}.Problems(), []string{"container:required:", "image:required:"}},
		"没写改什么":    {SetResourcesParams{Container: "app"}.Problems(), []string{":nothing_to_change:"}},
		"目标两处都不对":  {TargetProblems("Bad_NS", "atlhyper-dev/plan-sandbox"), []string{"namespace:invalid_name:Bad_NS", "name:invalid_name:atlhyper-dev/plan-sandbox"}},
	} {
		if g := codes(c.got); !reflect.DeepEqual(g, c.want) {
			t.Errorf("%s：%v，要 %v", name, g, c.want)
		}
	}
}

// Validate 只返回第一处、说明与原来一字不差（Agent 执行前用的就是它）；多处有问题时每次都返回同一处
func TestValidate_FirstProblemKeepsMessages(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"缺副本数":     {ScaleParams{}.Validate(), "replicas is required"},
		"副本数超出范围":  {ScaleParams{Replicas: int32Ptr(101)}.Validate(), "replicas must be between 0 and 100, got 101"},
		"换镜像缺容器":   {UpdateImageParams{Image: "nginx"}.Validate(), "container is required"},
		"换镜像缺镜像":   {UpdateImageParams{Container: "app"}.Validate(), "image is required"},
		"改资源缺容器":   {SetResourcesParams{Limits: map[string]string{"memory": "x"}}.Validate(), "container is required"},
		"改资源没写改什么": {SetResourcesParams{Container: "app"}.Validate(), "requests or limits is required"},
		"不认得的资源项":  {SetResourcesParams{Container: "app", Limits: map[string]string{"gpu": "1"}}.Validate(), "limits.gpu: only cpu and memory can be set"},
		"不是正数":     {SetResourcesParams{Container: "app", Limits: map[string]string{"cpu": "0"}}.Validate(), `limits.cpu must be positive, got "0"`},
		"上限低于申请": {SetResourcesParams{Container: "app", Requests: map[string]string{"memory": "2Gi"}, Limits: map[string]string{"memory": "1Gi"}}.Validate(),
			"memory: limit must not be below request (requests map[memory:2Gi], limits map[memory:1Gi])"},
		"命名空间不合法": {ValidateTarget("Bad_NS", "x"), `invalid target namespace: "Bad_NS"`},
		"名字不合法":   {ValidateTarget("ns", "a/b"), `invalid target name: "a/b"`},
	} {
		if c.err == nil || c.err.Error() != c.want {
			t.Errorf("%s：%v，要 %q", name, c.err, c.want)
		}
	}
	if err := (SetResourcesParams{Container: "app", Limits: map[string]string{"memory": "64MiB"}}).Validate(); err == nil ||
		err.Error() != `limits.memory: invalid quantity "64MiB": quantities must match the regular expression '^([+-]?[0-9.]+)([eEinumkKMGTP]*[-+]?[0-9]*)$'` {
		t.Errorf("数量写错：%v", err)
	}

	many := SetResourcesParams{Container: "app", Requests: map[string]string{"cpu": "x", "memory": "y"}, Limits: map[string]string{"cpu": "z", "memory": "w"}}
	first := many.Validate().Error()
	for i := 0; i < 50; i++ {
		if got := many.Validate().Error(); got != first {
			t.Fatalf("多处有问题时每次要返回同一处：%q / %q", first, got)
		}
	}
}
