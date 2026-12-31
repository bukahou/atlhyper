package outside

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 太大了只留最后几行整的；一直开着往后写的那一边接着写，不留下一大截空的
func TestTrimLogFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "agent.log")
	if err := trimLogFile(file, 100, 40); err != nil {
		t.Errorf("还没有这个文件：%v", err)
	}
	writer, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	say := func(line string) {
		t.Helper()
		if _, err := writer.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		content, _ := os.ReadFile(file)
		return string(content)
	}
	say(strings.Repeat("a", 50))
	if err := trimLogFile(file, 100, 40); err != nil || len(read()) != 51 {
		t.Errorf("不大也动了：%v %q", err, read())
	}
	say(strings.Repeat("b", 50))
	say("倒数第二行")
	say("最后一行")
	if err := trimLogFile(file, 100, 40); err != nil || read() != "倒数第二行\n最后一行\n" {
		t.Errorf("%v %q", err, read())
	}
	say("之后的")
	if read() != "倒数第二行\n最后一行\n之后的\n" {
		t.Errorf("接着写的 %q", read())
	}
}
