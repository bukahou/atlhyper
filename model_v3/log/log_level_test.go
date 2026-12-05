package log

import (
	"reflect"
	"testing"
)

// 一个级别类别对应的全部 severity（筛选、计数、结论共用这一张表）
func TestSeveritiesOf(t *testing.T) {
	for in, want := range map[string][]string{
		"error": {"ERROR", "SEVERE", "FATAL"}, "ERROR": {"ERROR", "SEVERE", "FATAL"}, "SEVERE": {"ERROR", "SEVERE", "FATAL"}, "FATAL": {"ERROR", "SEVERE", "FATAL"},
		"warn": {"WARN", "WARNING"}, "WARNING": {"WARN", "WARNING"}, "INFO": {"INFO"}, "DEBUG": {"DEBUG"},
	} {
		if got := SeveritiesOf(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%s → %v，want %v", in, got, want)
		}
	}
	var c LevelCounts
	c.Add("SEVERE", 2)
	c.Add("ERROR", 1)
	c.Add("WARNING", 3)
	c.Add("TRACE", 1)
	c.Add("FATAL", 4)
	if c.Error != 7 || c.Warn != 3 || c.Other != 1 {
		t.Errorf("%+v", c)
	}
}

// 一条日志属于哪个级别类别（页面按它配色，不再各自认 severity）
func TestLevelOf(t *testing.T) {
	for in, want := range map[string]string{
		"ERROR": LevelError, "SEVERE": LevelError, "FATAL": LevelError, "error": LevelError,
		"WARN": LevelWarn, "WARNING": LevelWarn, "INFO": LevelInfo,
		"DEBUG": LevelOther, "TRACE": LevelOther, "": LevelOther,
	} {
		if got := LevelOf(in); got != want {
			t.Errorf("%q → %q，want %q", in, got, want)
		}
	}
}
