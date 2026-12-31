package hosthealth

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"AtlHyper/atlhyper_agent/diskhealth"
	"AtlHyper/atlhyper_master_v2/model"
)

// 规格里列的取值与代码里的是同一份；读不到的原因与读盘的小程序会写的一样
func TestSpec_ListsEveryValue(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string `yaml:"enum"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	same := func(schema, property string, want []string) {
		t.Helper()
		if got := doc.Components.Schemas[schema].Properties[property].Enum; !slices.Equal(got, want) {
			t.Errorf("%s.%s：规格 %v，代码 %v", schema, property, got, want)
		}
	}
	same("HealthReader", "state", text(model.HealthReaderStates()))
	same("HealthReader", "fix", text(model.HealthFixes()))
	same("HealthFinding", "code", text(model.HealthCodes()))
	same("HealthNote", "part", text(model.HealthParts()))
	same("DiskWear", "state", text(model.DiskWearStates()))
	same("DiskHealth", "unread", text(model.DiskUnreads()))
	same("DiskHealth", "unread", append([]string{""}, text([]diskhealth.Reason{diskhealth.OverUSB, diskhealth.OverNetwork, diskhealth.NotSupported, diskhealth.SMARTOff,
		diskhealth.Refused, diskhealth.NoAnswer, diskhealth.Unsure, diskhealth.NeverAwake})...))
}

func text[T ~string](list []T) (out []string) {
	for _, one := range list {
		out = append(out, string(one))
	}
	return out
}
