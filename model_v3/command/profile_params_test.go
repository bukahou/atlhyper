package command

import "testing"

func TestCaptureProfileParams(t *testing.T) {
	ok := []CaptureProfileParams{{Kind: "cpu", Seconds: 10}, {Kind: "cpu", Seconds: 30}, {Kind: "heap"}, {Kind: "goroutine"}}
	for _, p := range ok {
		if err := p.Validate(); err != nil {
			t.Errorf("%+v：%v", p, err)
		}
	}
	bad := []CaptureProfileParams{{Kind: "cpu"}, {Kind: "cpu", Seconds: 600}, {Kind: "heap", Seconds: 5}, {Kind: "block"}, {}}
	for _, p := range bad {
		if p.Validate() == nil {
			t.Errorf("%+v 应不合格", p)
		}
	}
	if (CaptureProfileParams{Kind: "cpu", Seconds: 30}).Path() != "profile?seconds=30" || (CaptureProfileParams{Kind: "heap"}).Path() != "heap" {
		t.Error("路径")
	}
}
