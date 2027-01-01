package machines

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/model_v3/machine"
)

// 带着哪几种架构的就有哪几个校验和；一份都没有带时不说自己带着哪一版
func TestPrograms(t *testing.T) {
	dir := t.TempDir()
	if p := newProgramStore(dir); len(p.sums()) != 0 || p.Version() != "" {
		t.Errorf("没有带：%v %q", p.sums(), p.Version())
	}
	p := newProgramStore(dir)
	if err := os.WriteFile(p.Path(machine.PlatformOf("", "arm64")), []byte("程序"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("程序"))
	if got := p.sums(); len(got) != 1 || got[machine.PlatformOf("", "arm64")] != hex.EncodeToString(sum[:]) || p.Version() == "" {
		t.Errorf("%v %q", got, p.Version())
	}
}

// 脚本从主控下载程序：核对校验和，跑得起来才往下走；已经是这一版的不再下载；主控没有带这种架构的说清楚
func TestInstallScript_GetsTheProgram(t *testing.T) {
	var packed bytes.Buffer
	zip := gzip.NewWriter(&packed)
	_, _ = zip.Write([]byte("#!/bin/sh\necho 4.1.0\n"))
	_ = zip.Close()
	sum := sha256.Sum256(packed.Bytes())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/machines/"+onAMD64.ProgramFile() || r.Header.Get("Authorization") != "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(packed.Bytes())
	}))
	defer server.Close()
	for name, tc := range map[string]struct{ sum, arch, before, want string }{
		"下载下来":     {hex.EncodeToString(sum[:]), "amd64", "", "装上 4.1.0"},
		"已经是这一版":   {hex.EncodeToString(sum[:]), "amd64", "atlhyper-agent 4.1.0 amd64 " + hex.EncodeToString(sum[:]), "already the right one"},
		"不是那个文件":   {strings.Repeat("0", 64), "amd64", "", "is not the program"},
		"没有带这种架构的": {"", "arm64", "", "has no program for arm64"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "versions"), []byte(tc.before+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		script := string(installScript("4.1.0", "", map[machine.Platform]string{machine.PlatformOf("", tc.arch): tc.sum}))
		said := runPart(t, script, "PROGRAMS="+dir+" arch="+tc.arch+" to="+server.URL+"\nwork=$(mktemp -d "+dir+"/work.XXXX)\n(get_program; [ ! -d \"$work/new\" ] || echo \"装上 $(\"$work/new/bin/atlhyper-agent\")\") 2>&1 | sed \"s|$work||\" || true\n")
		if !strings.Contains(said, tc.want) || strings.Contains(said, "装上") != strings.Contains(tc.want, "装上") {
			t.Errorf("%s：%s", name, said)
		}
	}
}
