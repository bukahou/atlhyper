package channel

import (
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

func TestJoinChoices(t *testing.T) {
	for want, names := range map[string][]string{"": nil, "a": {"a"}, "a 或 b": {"a", "b"}, "a、b 或 c": {"a", "b", "c"}} {
		if got := joinChoices(names); got != want {
			t.Errorf("%v 写成 %q，应为 %q", names, got, want)
		}
	}
}

// 没写全的、登记两次的当场退出
func TestRegister_RefusesIncomplete(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("没写全的说明也登记上了")
		}
	}()
	Register(Description{Type: "nobody"})
}

// 配置里可能有凭据：连着接收人一起打印出来也只有占位文字
func TestReceiverConfig_NotPrinted(t *testing.T) {
	r := database.NotifyReceiver{Name: "ops", Config: `{"webhookUrl":"https://hooks.example.com/placeholder"}`}
	for _, format := range []string{"%v", "%+v", "%s"} {
		if got, want := fmt.Sprintf(format, r.Config), "[已隐藏]"; got != want {
			t.Errorf("%s 打印出 %q", format, got)
		}
	}
	if got := fmt.Sprintf("%+v", &r); got != "&{ID:0 Name:ops Type: Enabled:false Config:[已隐藏] CreatedAt:0001-01-01 00:00:00 +0000 UTC UpdatedAt:0001-01-01 00:00:00 +0000 UTC}" {
		t.Errorf("接收人打印成 %s", got)
	}
}
