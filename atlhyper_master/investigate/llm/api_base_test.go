package llm

import "testing"

// 末尾写不写版本、带不带斜杠都是同一处；版本只认路径的最后一段，主机名、查询参数、别的路径都不动
func TestAPIBase(t *testing.T) {
	for raw, want := range map[string]string{
		"http://host:8000":                        "http://host:8000",
		"http://host:8000/":                       "http://host:8000",
		"http://host:8000/v1":                     "http://host:8000",
		"http://host:8000/v1/":                    "http://host:8000",
		"https://gw.example.com/openai":           "https://gw.example.com/openai",
		"https://gw.example.com/openai/v1/":       "https://gw.example.com/openai",
		"https://gw.example.com/v1/openai":        "https://gw.example.com/v1/openai",
		"https://gw.example.com/apiv1":            "https://gw.example.com/apiv1",
		"https://gw.example.com/v1beta":           "https://gw.example.com/v1beta",
		"https://gw.example.com/a%2Fb/v1":         "https://gw.example.com/a%2Fb",
		"https://gw.example.com/v1?tenant=a/v1":   "https://gw.example.com?tenant=a/v1",
		"https://v1":                              "https://v1",
		"https://gw.example.com/openai?tenant=v1": "https://gw.example.com/openai?tenant=v1",
	} {
		if got, err := APIBase(raw, "v1"); err != nil || got.String() != want {
			t.Errorf("%s → %v（%v），应为 %s", raw, got, err, want)
		}
	}
	if got, err := APIBase("http://host:port", "v1"); err == nil {
		t.Errorf("读不懂的地址应报错：%v", got)
	}
}
