package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
)

// carried 一个放着三种程序的目录，与镜像里的一样
func carried(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, platform := range machines.ProgramPlatforms {
		if err := os.WriteFile(filepath.Join(dir, platform.ProgramFile()), []byte("packed for "+platform.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mac := agentrelease.Release{Version: "mac-1234567", OS: "darwin", Arch: "arm64", Built: time.Unix(builtAt-60, 0), Size: 1, SHA256: strings.Repeat("ab", 32)}
	if err := os.WriteFile(filepath.Join(dir, macPlatform.ReleaseFile()), mac.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func scriptWith(trusted agentrelease.Keys, templates, keyFile, dir string) (content []byte, notes string, err error) {
	var out, said bytes.Buffer
	err = describeScript([]string{"-version", buildinfo.Version(), "-built", "1767088800", "-templates", templates, "-key-file", keyFile, dir}, trusted, time.Unix(builtAt, 0), &out, &said)
	return out.Bytes(), said.String(), err
}

const templates = "../../atlhyper_master_v2/machines"

// 构建镜像时签的，就是主控起来之后拼出来给机器的那一份：两处拼的一字不差
func TestScript_IsTheOneTheMasterGives(t *testing.T) {
	keysFile, private := write(t, "keys.txt", ""), filepath.Join(t.TempDir(), "private")
	if err := newKey(keysFile, "ci", private, io.Discard); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(keysFile)
	trusted, _ := agentrelease.ParseKeys(string(content))
	dir := carried(t)
	from, err := filepath.Abs(templates)
	if err != nil {
		t.Fatal(err)
	}
	encoded, notes, err := scriptWith(trusted, from, private, dir)
	if err != nil || notes != "" {
		t.Fatalf("%v %s", err, notes)
	}
	about, err := agentrelease.ParseScript(encoded)
	if err != nil || trusted.Verify(about) != nil || about.Version != buildinfo.Version() || about.Built.Unix() != builtAt {
		t.Fatalf("%v %+v", err, about)
	}
	work := t.TempDir() // 主控从工作目录下的 machine-agent 里拿
	if err := os.Rename(dir, filepath.Join(work, "machine-agent")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	given := machines.InstallScript()
	if !about.Describes(given) || !bytes.Contains(given, []byte("\nVERSION=mac-1234567 ")) {
		t.Error("主控给的不是签过的那一份")
	}
}

// 没有私钥时照样写得出说明，只是没有签名；私钥不进说明
func TestScript_WithoutKeyStillWorks(t *testing.T) {
	private, _, _ := agentrelease.NewKey()
	for name, file := range map[string]string{"没有给": "", "空的": write(t, "empty", "\n"), "不是信得过的那一把": write(t, "other", private)} {
		encoded, notes, err := scriptWith(nil, templates, file, carried(t))
		about, err2 := agentrelease.ParseScript(encoded)
		if err != nil || err2 != nil || about.Signed() || !strings.Contains(notes, "没有签名") || strings.Contains(notes+string(encoded), strings.TrimPrefix(private, "atlhyper-agent-private-key:")) {
			t.Errorf("%s：%v %v %q", name, err, err2, notes)
		}
	}
}

// 拼不出主控会给的那一份的，当场停下
func TestScript_RefusesWhatItCannotCompose(t *testing.T) {
	noMac := carried(t)
	if err := os.Remove(filepath.Join(noMac, macPlatform.ReleaseFile())); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ templates, dir string }{
		"带着 Mac 的程序，说不出它是哪一版": {templates, noMac},
		"模板不在":    {t.TempDir(), carried(t)},
		"一个程序都没有": {templates, t.TempDir()},
	} {
		if encoded, _, err := scriptWith(nil, tc.templates, "", tc.dir); err == nil || len(encoded) > 0 {
			t.Errorf("%s：没有停下", name)
		}
	}
	for _, built := range []string{"0", "1767300000"} {
		if err := describeScript([]string{"-version", "ci", "-built", built, "-templates", templates, carried(t)}, nil, time.Unix(builtAt, 0), io.Discard, io.Discard); err == nil {
			t.Errorf("时刻写成 %s 也收", built)
		}
	}
}
