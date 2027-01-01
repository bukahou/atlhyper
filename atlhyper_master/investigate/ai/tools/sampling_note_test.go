package tools

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

func TestSamplingNote(t *testing.T) {
	if samplingNote(nil) != "" {
		t.Error("全送的不说")
	}
	if got := samplingNote(&model.TraceSampling{Percent: 10, Scaled: true}); !strings.Contains(got, "约 10%") || !strings.Contains(got, "乘回去") {
		t.Errorf("比例写在链路里的：%s", got)
	}
	if got := samplingNote(&model.TraceSampling{Percent: 25}); !strings.Contains(got, "4 倍") || strings.Contains(got, "乘回去") {
		t.Errorf("没写比例的：%s", got)
	}
}

// 给模型的次数是估计的，另写真正收到几个；全送的不多出一项
func TestNumbersOf_Sampled(t *testing.T) {
	n := numbersOf(apm.OperationStats{SpanCount: 18, ErrorCount: 3, SuccessRate: 0.8333, Weight: 10})
	if n.Requests != 180 || n.Errors != 30 || n.Received != 18 {
		t.Errorf("%+v", n)
	}
	if n = numbersOf(apm.OperationStats{SpanCount: 18, ErrorCount: 3, SuccessRate: 0.8333}); n.Requests != 18 || n.Received != 0 {
		t.Errorf("全送的：%+v", n)
	}
}
