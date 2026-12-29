package main

import (
	"bytes"
	"strings"
	"testing"
)

const (
	celeron = "processor\t: 0\nmodel name\t: Intel(R) Celeron(R) N4100\nflags\t\t: fpu sse4_1 sse4_2 movbe popcnt aes\n"
	modern  = "processor\t: 0\nflags\t\t: fpu sse4_2 movbe popcnt aes xsave avx f16c rdrand fma bmi1 avx2 bmi2 abm\n"
)

func TestJudgeClickhouseCPU(t *testing.T) {
	for _, c := range []struct {
		name, image, arch, info string
		ok                      bool
		says                    string
	}{
		{"新机器", "docker.io/clickhouse/clickhouse-server:26.8", "amd64", modern, true, ""},
		{"老机器、26.8", "docker.io/clickhouse/clickhouse-server:26.8", "amd64", celeron, false, "clickhouse-server:26.3"},
		{"老机器、26.6 的某一次", "clickhouse/clickhouse-server:26.6.1.17-alpine", "amd64", celeron, false, "avx2"},
		{"老机器、现在默认的 24.8", "docker.io/clickhouse/clickhouse-server:24.8", "amd64", celeron, true, "不需要"},
		{"老机器、26.3", "clickhouse/clickhouse-server:26.3", "amd64", celeron, true, "不需要"},
		{"老机器、27.1", "clickhouse/clickhouse-server:27.1", "amd64", celeron, false, ""},
		{"老机器、自己的镜像", "registry.example.com:5000/db/clickhouse:stable", "amd64", celeron, true, "看不出是哪一版"},
		{"老机器、只写摘要", "clickhouse/clickhouse-server@sha256:26.8", "amd64", celeron, false, ""},
		{"ARM", "clickhouse/clickhouse-server:26.8", "arm64", "", true, ""},
		{"读不出指令表", "clickhouse/clickhouse-server:26.8", "amd64", "processor: 0\n", true, ""},
	} {
		message, ok := judgeClickhouseCPU(c.image, c.arch, c.info)
		if ok != c.ok || !strings.Contains(message, c.says) {
			t.Errorf("%s：%v，%s", c.name, ok, message)
		}
	}
}

func TestCheckClickhouseCPU_Usage(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"check-clickhouse-cpu"}, &out, &errs); code != 2 {
		t.Errorf("没给镜像：退出码 %d", code)
	}
	// 现在默认的那一版在哪台机器上都过
	if code := run([]string{"check-clickhouse-cpu", "--image", "docker.io/clickhouse/clickhouse-server:24.8"}, &out, &errs); code != 0 {
		t.Errorf("退出码 %d：%s", code, errs.String())
	}
}
