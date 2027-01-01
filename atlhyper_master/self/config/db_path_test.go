package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// imageDataDir 从主控镜像的 Dockerfile 读出运行阶段的工作目录与建好的数据目录
func imageDataDir(t *testing.T) (workdir, dataDir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "docker", "Dockerfile.controller"))
	if err != nil {
		t.Fatal(err)
	}
	stages := strings.Split(string(raw), "\nFROM ")
	runtime := stages[len(stages)-1]
	for _, line := range strings.Split(runtime, "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 2 && fields[0] == "WORKDIR":
			workdir = fields[1]
		case len(fields) >= 4 && fields[0] == "RUN" && fields[1] == "mkdir" && fields[2] == "-p":
			dataDir = fields[3]
		}
	}
	if workdir == "" || dataDir == "" {
		t.Fatalf("Dockerfile 运行阶段里没找到 WORKDIR（%q）或数据目录（%q）", workdir, dataDir)
	}
	return workdir, dataDir
}

// 主控与 Station 的镜像用普通用户运行（写数字：K8s 的 runAsNonRoot 认不出名字是不是 root）；
// 主控的数据目录归这个用户，否则写不了库
func TestImages_RunAsNonRoot(t *testing.T) {
	const user = "10001:10001"
	for _, name := range []string{"Dockerfile.controller", "Dockerfile.station"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "docker", name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		runtime := text[strings.LastIndex(text, "\nFROM "):]
		if !strings.Contains(runtime, "\nUSER "+user+"\n") {
			t.Errorf("%s 的运行阶段没有 USER %s", name, user)
		}
		if name == "Dockerfile.controller" && !strings.Contains(runtime, "chown "+user+" /app/data") {
			t.Errorf("%s 的数据目录没有交给 %s", name, user)
		}
	}
}

// 不配 MASTER_DB_PATH 时，库落在镜像建好的数据目录（挂卷的地方）：
// 两处不一致时，只给数据目录挂卷的部署换容器后会新建空库
func TestDefaultDBPath_InImageDataDir(t *testing.T) {
	clearEnv(t)
	setRequired(t)
	c := mustLoad(t)
	workdir, dataDir := imageDataDir(t)
	got := filepath.Dir(c.Database.Path)
	if !filepath.IsAbs(c.Database.Path) {
		got = filepath.Join(workdir, got)
	}
	if got != dataDir {
		t.Errorf("镜像里默认库目录 %s，want 数据目录 %s", got, dataDir)
	}
}

// 显式配了路径：照用，旧默认位置有库也不换
func TestResolveDBPath_ExplicitPathUnchanged(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, legacyDefaultDBPath)
	explicit := filepath.Join(t.TempDir(), "master.db")
	path, legacy := ResolveDBPath(explicit)
	if path != explicit || legacy {
		t.Errorf("(%s, %v)，want (%s, false)", path, legacy, explicit)
	}
}

// 没配路径：新默认位置没有库、旧默认位置有库时沿用旧位置（不悄悄新建空库）；新位置有库或两处都没有时用新位置
func TestResolveDBPath_DefaultKeepsLegacyDatabase(t *testing.T) {
	cases := []struct {
		name       string
		files      []string
		wantPath   string
		wantLegacy bool
	}{
		{"两处都没有", nil, DefaultDBPath, false},
		{"只有旧位置有", []string{legacyDefaultDBPath}, legacyDefaultDBPath, true},
		{"新位置有", []string{DefaultDBPath}, DefaultDBPath, false},
		{"两处都有", []string{DefaultDBPath, legacyDefaultDBPath}, DefaultDBPath, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for _, f := range c.files {
				writeFile(t, f)
			}
			path, legacy := ResolveDBPath(DefaultDBPath)
			if path != c.wantPath || legacy != c.wantLegacy {
				t.Errorf("(%s, %v)，want (%s, %v)", path, legacy, c.wantPath, c.wantLegacy)
			}
		})
	}
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
}
