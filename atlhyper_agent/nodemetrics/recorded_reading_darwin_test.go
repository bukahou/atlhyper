package nodemetrics

import (
	"strings"
	"testing"

	"AtlHyper/model_v3/machine/macreading"
)

// 各层测试用的那一份（macreading）与现在读出来的一样：名字、标签都还在。读法改了，那一份要跟着换
func TestMac_SameNamesAsTheRecordedReading(t *testing.T) {
	samples, err := macreading.Samples()
	if err != nil {
		t.Fatal(err)
	}
	got := keys(readings(t, macNode(t)))
	for _, s := range samples {
		found := false
		for _, series := range got {
			same := strings.HasPrefix(series, s.Name+"{")
			for label := range s.Labels {
				same = same && strings.Contains(series, label+"=")
			}
			found = found || same
		}
		if !found {
			t.Errorf("没有读到 %s %v", s.Name, s.Labels)
		}
	}
}
