package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 镜像装的是这个程序（与 Agent）、入口就是它（清单只写子命令），用普通用户运行（写数字：runAsNonRoot 认不出名字是不是 root）
func TestImage_RunsThisProgramAsNonRoot(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "docker", "Dockerfile.station"))
	if err != nil {
		t.Fatal(err)
	}
	build, runtime, ok := strings.Cut(string(raw), "\nFROM alpine:")
	if !ok {
		t.Fatal("没有找到运行阶段")
	}
	if !strings.Contains(build, "-o atlhyper-station ./cmd/atlhyper_station\n") {
		t.Error("构建的不是 cmd/atlhyper_station")
	}
	// 每台节点上的 Agent 也在这个镜像里；少了编译标签，程序大一倍，每台节点都要拉
	if !strings.Contains(build, "go build -tags remove_all_sd ") || !strings.Contains(build, "-o atlhyper-agent ./cmd/atlhyper_agent\n") {
		t.Error("没有照样构建 cmd/atlhyper_agent")
	}
	for _, line := range []string{"USER 10001:10001", "COPY --from=builder /app/atlhyper-agent .", "COPY --from=builder /app/atlhyper-station .", `ENTRYPOINT ["./atlhyper-station"]`} {
		if !strings.Contains(runtime, "\n"+line+"\n") {
			t.Errorf("运行阶段没有 %s", line)
		}
	}
}
