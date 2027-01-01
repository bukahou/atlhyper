package logger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
)

func TestCanceled(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, dialErr := (&net.Dialer{}).DialContext(gone, "tcp", "127.0.0.1:1")
	real := errors.New("database is locked")
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"没有错误", nil, false},
		{"取消", context.Canceled, true},
		{"包着的取消", fmt.Errorf("读机器: %w", context.Canceled), true},
		{"连接时取消", dialErr, true},
		{"等到时限", context.DeadlineExceeded, false},
		{"别的错误", real, false},
		{"几样都是取消", errors.Join(context.Canceled, fmt.Errorf("第二样: %w", context.Canceled)), true},
		{"取消里夹着别的错误", errors.Join(context.Canceled, real), false},
		{"包着的合并，夹着别的错误", fmt.Errorf("清理: %w", errors.Join(real, context.Canceled)), false},
	}
	for _, c := range cases {
		if got := Canceled(c.err); got != c.want {
			t.Errorf("%s：%v，应为 %v（%v）", c.name, got, c.want, c.err)
		}
	}
}

// 带着取消的 WARN / ERROR 记成 INFO，话照写；别的错误级别不变
func TestModule_CanceledIsNotAFailure(t *testing.T) {
	resetExportForTest(t)
	var buf bytes.Buffer
	Init(Config{Level: "info", Format: "text", Output: &buf})
	exp := newCaptureHandler()
	SetExport(exp)
	log := Module("Machines")
	canceled, failed := fmt.Errorf("查询: %w", context.Canceled), errors.New("disk I/O error")

	log.Warn("一", "machine", "node-1", "err", canceled)
	log.Error("二", slog.Any("err", canceled))
	log.WarnContext(context.Background(), "三", "err", canceled)
	log.ErrorContext(context.Background(), "四", "err", canceled)
	Warn("五", "err", canceled)
	Error("六", "err", canceled)
	log.Warn("七", "err", failed)
	log.Error("八", "err", failed)
	log.Warn("九")
	log.Slog().Error("十", "err", canceled) // 交给外部库的那一种写法

	var got []string
	for _, r := range exp.all() {
		got = append(got, r.record.Message+r.record.Level.String())
	}
	want := "一INFO 二INFO 三INFO 四INFO 五INFO 六INFO 七WARN 八ERROR 九WARN 十INFO"
	if strings.Join(got, " ") != want {
		t.Errorf("级别：%s\n应为：%s", strings.Join(got, " "), want)
	}
	if !strings.Contains(buf.String(), "machine=node-1") || !strings.Contains(buf.String(), "context canceled") {
		t.Errorf("话与字段照写：%s", buf.String())
	}
}

// 配成只记 WARN 以上时，取消的那几条不写
func TestModule_CanceledBelowLevel(t *testing.T) {
	resetExportForTest(t)
	var buf bytes.Buffer
	Init(Config{Level: "warn", Format: "text", Output: &buf})
	Module("X").Error("走了", "err", context.Canceled)
	Module("X").Error("坏了", "err", errors.New("disk I/O error"))
	if got := buf.String(); strings.Contains(got, "走了") || !strings.Contains(got, "坏了") {
		t.Errorf("%s", got)
	}
}
