package mysql

import (
	"encoding/json"
	"reflect"
	"testing"
)

// 该清的清、其余一项不少：次序照旧，不认得的项、数字的写法都留着；清过的再来一次不算
func TestExpireStepContent(t *testing.T) {
	const withheld = `"withheld":{"reason":"expired","label":"logs"}`
	for name, c := range map[string]struct {
		steps, want string
		expired     bool
	}{
		"内容档清空，别的不动": {
			`[{"round":1,"thinking":"t","toolCalls":[{"tool":"a","resultSummary":"日志","access":{"permission":"logs.read","sensitivity":"S1"},"label":"logs","ms":1.50},` +
				`{"tool":"b","resultSummary":"风险","access":{"sensitivity":"S0"}},7]},"x",{"round":2}]`,
			`[{"round":1,"thinking":"t","toolCalls":[{"tool":"a","resultSummary":"","access":{"permission":"logs.read","sensitivity":"S1"},"label":"logs","ms":1.50,` + withheld + `},` +
				`{"tool":"b","resultSummary":"风险","access":{"sensitivity":"S0"}},7]},"x",{"round":2}]`, true},
		"没有标签的占位写空": {
			`[{"toolCalls":[{"resultSummary":"日志","access":{"sensitivity":"S1"}}]}]`,
			`[{"toolCalls":[{"resultSummary":"","access":{"sensitivity":"S1"},"withheld":{"reason":"expired","label":""}}]}]`, true},
		"已经标了占位的": {`[{"toolCalls":[{"resultSummary":"日志","access":{"sensitivity":"S1"},` + withheld + `}]}]`, "", false},
		"摘要本来就空的": {`[{"toolCalls":[{"resultSummary":"","access":{"sensitivity":"S1"}}]}]`, "", false},
		"没有摘要的":   {`[{"toolCalls":[{"access":{"sensitivity":"S1"}}]}]`, "", false},
		"不是数组":    {`{"toolCalls":"S1"}`, "", false},
		"不是 JSON": {`x`, "", false},
		"空的":      {``, "", false},
	} {
		got, expired := expireStepContent(c.steps)
		if expired != c.expired {
			t.Errorf("%s：改没改 %v，应是 %v", name, expired, c.expired)
			continue
		}
		if !c.expired {
			if got != c.steps {
				t.Errorf("%s：没改的要原样：%s", name, got)
			}
			continue
		}
		var gotValue, wantValue any
		if err := json.Unmarshal([]byte(got), &gotValue); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(c.want), &wantValue); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotValue, wantValue) {
			t.Errorf("%s：\n%s\n应是\n%s", name, got, c.want)
		}
		if _, again := expireStepContent(got); again {
			t.Errorf("%s：清过的又算了一次", name)
		}
	}
}
