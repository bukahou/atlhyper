package model

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

func TestSamplingOf(t *testing.T) {
	tenth := &apm.MeteredRequests{Requests: 1000, Spans: 104}
	for _, c := range []struct {
		name    string
		weight  float64
		metered *apm.MeteredRequests
		want    *TraceSampling
	}{
		{"全送", 0, nil, nil},
		{"全送，也对得上", 0, &apm.MeteredRequests{Requests: 1000, Spans: 1000}, nil},
		{"比例写在链路里", 10, tenth, &TraceSampling{Percent: 10, Scaled: true}},
		{"比例很小", 400, nil, &TraceSampling{Percent: 0.3, Scaled: true}},
		{"没写比例，与应用自己数的对出来", 0, tenth, &TraceSampling{Percent: 10}},
	} {
		got := SamplingOf(c.weight, c.metered)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s：%+v，应当是 %+v", c.name, got, c.want)
		}
	}
}
