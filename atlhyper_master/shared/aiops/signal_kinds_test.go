package aiops_test

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

var (
	signalConst = regexp.MustCompile(`(?m)^\s*Signal[A-Za-z0-9]+\s*=\s*"([a-z0-9_]+)"`)
	specSignals = regexp.MustCompile(`enum: \[(container_crash, [^\]]*)\]`)
)

// 信号的种类在三处列的是同一份：代码里的常量、各语言的叫法、接口规格的枚举（证据与结论两处）。少一处，页面或通知就会落回「其他」
func TestSignalKinds_SameEverywhere(t *testing.T) {
	src, err := os.ReadFile("incident_detail.go")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, m := range signalConst.FindAllStringSubmatch(string(src), -1) {
		want = append(want, m[1])
	}
	slices.Sort(want)
	if !slices.Contains(want, aiops.SignalOther) || !slices.Contains(want, aiops.SignalLogWarnings) {
		t.Fatalf("没认出代码里的种类：%v", want)
	}
	for _, lang := range wording.Languages() {
		if got := slices.Sorted(maps.Keys(wording.Of(lang).Words.Signals)); !slices.Equal(got, want) {
			t.Errorf("%s 的叫法与代码里的种类对不上：\n叫法 %v\n代码 %v", lang, got, want)
		}
	}
	spec, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lists := specSignals.FindAllStringSubmatch(string(spec), -1)
	if len(lists) != 2 {
		t.Fatalf("规格里列信号种类的地方应当是两处，找到 %d 处", len(lists))
	}
	for _, m := range lists {
		got := strings.Split(m[1], ", ")
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("规格里列的与代码里的种类对不上：\n规格 %v\n代码 %v", got, want)
		}
	}
}
