package hosthealth

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"AtlHyper/atlhyper_agent/diskhealth"
	"AtlHyper/atlhyper_master/shared/model"
)

// 规格里列的取值与代码里的是同一份；读不到的原因与读盘的小程序会写的一样
func TestSpec_ListsEveryValue(t *testing.T) {
	raw, err := os.ReadFile("../../../api/openapi.yaml")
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

// 说明书三种语言写的「什么时候通知」与判断用的一样
func TestREADME_WhenItTells(t *testing.T) {
	months := model.HealthWearOutDays / 30
	for path, wears := range map[string]string{"README.md": "within three months", "docs/static/readme/README_zh.md": "三个月内到头", "docs/static/readme/README_ja.md": "3 か月以内"} {
		content, err := os.ReadFile("../../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), fmt.Sprintf(" %d%% ", model.HealthWearWarnPct)) && !strings.Contains(string(content), fmt.Sprintf(" %d%%，", model.HealthWearWarnPct)) || months != 3 || !strings.Contains(string(content), wears) {
			t.Errorf("%s 写的与判断的不一样：寿命用掉 %d%%、%d 个月内到头", path, model.HealthWearWarnPct, months)
		}
	}
}
