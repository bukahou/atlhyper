package envkeys

import (
	"strings"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
)

type nested struct {
	Timeout time.Duration `env:"NESTED_TIMEOUT"`
}

type sample struct {
	Nested nested
	Size   int    `env:"SAMPLE_SIZE"`
	Name   string `env:"SAMPLE_NAME,required"`
}

// 报错里要写运维认得的变量名：格式不对的、没有给的都是，嵌在里面的一层也是
func TestNamed(t *testing.T) {
	_, err := env.ParseAsWithOptions[sample](env.Options{Environment: map[string]string{"NESTED_TIMEOUT": "soon", "SAMPLE_SIZE": "many"}})
	if err == nil {
		t.Fatal("要有错误")
	}
	got := Named(err, sample{}).Error()
	for _, want := range []string{"NESTED_TIMEOUT: 格式不对", "SAMPLE_SIZE: 格式不对", "SAMPLE_NAME"} {
		if !strings.Contains(got, want) {
			t.Errorf("报错里没有 %q：%s", want, got)
		}
	}
	if Named(nil, sample{}) != nil {
		t.Error("没有错误时要是 nil")
	}
}
