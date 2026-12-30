package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/common/agentrelease"
)

const builtAt = 1767088800

func write(t *testing.T, name, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func describeWith(t *testing.T, trusted agentrelease.Keys, keyFile string) (agentrelease.Release, string, error) {
	t.Helper()
	var out, notes bytes.Buffer
	err := describe([]string{"-version", "ci", "-arch", "arm64", "-built", "1767088800", "-key-file", keyFile, write(t, "program", "a program")}, trusted, time.Unix(builtAt, 0), &out, &notes)
	if err != nil {
		return agentrelease.Release{}, notes.String(), err
	}
	r, err := agentrelease.Parse(out.Bytes())
	return r, notes.String(), err
}

// 生成一把 → 公钥进了 keys.txt → 用私钥签的它认；原来的几把还在
func TestNewKey_SignsWhatItsPublicHalfAccepts(t *testing.T) {
	keys, private := write(t, "keys.txt", "# 说明\n"), filepath.Join(t.TempDir(), "private")
	if err := newKey(keys, "first", private, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := newKey(keys, "second", private+"-2", io.Discard); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(keys)
	trusted, err := agentrelease.ParseKeys(string(content))
	if err != nil || len(trusted) != 2 || !strings.HasPrefix(string(content), "# 说明\nfirst ") {
		t.Fatalf("%v\n%s", err, content)
	}
	for _, file := range []string{private, private + "-2"} {
		if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
			t.Errorf("私钥那个文件是 %o", info.Mode().Perm())
		}
		r, notes, err := describeWith(t, trusted, file)
		if err != nil || trusted.Verify(r) != nil || notes != "" {
			t.Errorf("签了不认：%v %s", err, notes)
		}
		if r.Version != "ci" || r.Arch != "arm64" || r.OS != "linux" || r.Built.Unix() != builtAt || r.Size != int64(len("a program")) {
			t.Errorf("说明写的是 %+v", r)
		}
	}
	if err := newKey(keys, "third", private, io.Discard); err == nil {
		t.Error("把已经有的私钥盖掉了")
	}
}

func TestNewKey_NotIntoARepository(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "deep", "er"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, "deep", "er", "private")
	if err := newKey(write(t, "keys.txt", ""), "first", file, io.Discard); err == nil {
		t.Error("私钥写进了仓里")
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("报了错，文件还是写了")
	}
}

// 没有私钥时照样写得出说明，只是没有签名：流水线照常绿
func TestDescribe_WithoutKeyStillWorks(t *testing.T) {
	private, _, _ := agentrelease.NewKey()
	for name, file := range map[string]string{"没有给": "", "没有这个文件": filepath.Join(t.TempDir(), "none"), "空的": write(t, "empty", "\n"), "不是信得过的那一把": write(t, "other", private)} {
		r, notes, err := describeWith(t, nil, file)
		if err != nil || r.Signed() || !strings.Contains(notes, "不能从网页更新") {
			t.Errorf("%s：%v %q", name, err, notes)
		}
		if strings.Contains(notes, strings.TrimPrefix(private, "atlhyper-agent-private-key:")) {
			t.Error("说明里带着私钥")
		}
	}
}

// 贴错了东西要当场说，不带着内容
func TestDescribe_RefusesWhatIsNotAKey(t *testing.T) {
	_, notes, err := describeWith(t, nil, write(t, "wrong", "hunter2-hunter2"))
	if err == nil || strings.Contains(err.Error()+notes, "hunter2") {
		t.Errorf("%v %q", err, notes)
	}
}

func TestDescribe_NeedsAPlausibleTime(t *testing.T) {
	program := write(t, "program", "a program")
	for _, built := range []string{"0", "1767300000"} {
		if err := describe([]string{"-version", "ci", "-arch", "amd64", "-built", built, program}, nil, time.Unix(builtAt, 0), io.Discard, io.Discard); err == nil {
			t.Errorf("时刻写成 %s 也收", built)
		}
	}
}
