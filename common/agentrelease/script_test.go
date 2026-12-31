package agentrelease

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func scriptOf(content string) Script {
	return DescribeScript("4.1.0-abc", time.Unix(1767088800, 0), []byte(content))
}

func signedBoth(t *testing.T) (Keys, Release, Script) {
	t.Helper()
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := ParsePrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Release{Version: "4.1.0-abc", OS: "linux", Arch: "amd64", Built: time.Unix(1767088800, 0), Size: 10, SHA256: strings.Repeat("a", 64)}.SignedWith(key)
	if err != nil {
		t.Fatal(err)
	}
	s, err := scriptOf("#!/bin/sh\n").SignedWith(key)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := ParseKeys("ci " + public)
	if err != nil {
		t.Fatal(err)
	}
	return keys, r, s
}

func TestScript_RoundTripAndOnlyOneSpelling(t *testing.T) {
	keys, _, s := signedBoth(t)
	back, err := ParseScript(s.Encode())
	if err != nil || keys.Verify(back) != nil || back.Version != "4.1.0-abc" || back.Built.Unix() != 1767088800 {
		t.Fatalf("%v %+v", err, back)
	}
	if !back.Describes([]byte("#!/bin/sh\n")) || back.Describes([]byte("#!/bin/sh \n")) || back.Describes([]byte("#!/bin/sH\n")) || back.Describes(nil) {
		t.Error("改过一个字也算是它，或就是它却不算")
	}
	text := string(s.Encode())
	for name, changed := range map[string]string{
		"多一行": text + "x=1\n", "少最后的换行": strings.TrimSuffix(text, "\n"), "换了先后": strings.Replace(text, "version=4.1.0-abc\nbuilt=1767088800\n", "built=1767088800\nversion=4.1.0-abc\n", 1),
		"大小写成别的样子": strings.Replace(text, "size=10", "size=010", 1), "太长": text + strings.Repeat("x", MaxEncoded),
		"大得离谱": strings.Replace(text, "size=10", "size=99999999", 1), "空的": "",
	} {
		if _, err := ParseScript([]byte(changed)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s：%v", name, err)
		}
	}
	for name, changed := range map[string]string{"版本": strings.Replace(text, "4.1.0-abc", "4.1.0-abd", 1), "时刻": strings.Replace(text, "built=17", "built=18", 1)} {
		if s, err := ParseScript([]byte(changed)); err != nil || !errors.Is(keys.Verify(s), ErrSignature) {
			t.Errorf("改了%s，签名还对得上：%v", name, err)
		}
	}
	unsigned, err := ParseScript(scriptOf("x").Encode())
	if err != nil || !errors.Is(keys.Verify(unsigned), ErrUnsigned) {
		t.Errorf("没有签名的：%v", err)
	}
}

// 同一把钥匙签的两种说明，哪一种都当不成另一种：连着签名一起搬过去也不行
func TestStatements_CannotStandInForEachOther(t *testing.T) {
	keys, r, s := signedBoth(t)
	if _, err := ParseScript(r.Encode()); !errors.Is(err, ErrMalformed) {
		t.Errorf("程序的发布说明当成了脚本的：%v", err)
	}
	if _, err := Parse(s.Encode()); !errors.Is(err, ErrMalformed) {
		t.Errorf("脚本的说明当成了程序的：%v", err)
	}
	if program, script := firstLine(r.Encode()), firstLine(s.Encode()); program == script || program != "atlhyper-agent release 1" || script != "atlhyper-machine install script 1" {
		t.Errorf("第一行没有说清各是什么：%q %q", program, script)
	}
	moved := s
	moved.signature = r.signature
	if err := keys.Verify(moved); !errors.Is(err, ErrSignature) {
		t.Errorf("程序的签名搬到脚本的说明上：%v", err)
	}
}

// 说得出是哪一把签的：换了钥匙以后，看得出装着的程序认不认得
func TestKeys_Signer(t *testing.T) {
	first, _, byFirst := signedBoth(t)
	second, _, bySecond := signedBoth(t)
	both := append(append(Keys{}, first...), second...)
	ids := both.IDs()
	if len(ids) != 2 || ids[0] == ids[1] || len(ids[0]) != 16 || ids[0] != first.IDs()[0] {
		t.Fatalf("%q", ids)
	}
	for i, s := range []Script{byFirst, bySecond} {
		if id, err := both.Signer(s); err != nil || id != ids[i] {
			t.Errorf("第 %d 把签的说成 %q：%v", i+1, id, err)
		}
	}
	if id, err := first.Signer(bySecond); !errors.Is(err, ErrSignature) || id != "" {
		t.Errorf("不认得的那一把：%q %v", id, err)
	}
}

func firstLine(content []byte) string {
	line, _, _ := strings.Cut(string(content), "\n")
	return line
}

func TestComposeScript(t *testing.T) {
	parts := ScriptParts{Main: []byte("#!/bin/sh\nVERSION=@version@\nA=@sha256-linux-amd64@\nB=@sha256-linux-arm64@\n@atlhyper-run.sh@\n@install-mac.sh@\n"), Mac: []byte("V=@version-darwin@\nC=@sha256-darwin-arm64@\n"), RunCommand: []byte("run it\n")}
	var asked []string
	got := string(parts.Compose("4.1.0-abc", "mac-1", func(platform string) string {
		asked = append(asked, platform)
		return map[string]string{"linux-amd64": "aa", "darwin-arm64": "cc"}[platform]
	}))
	if want := "#!/bin/sh\nVERSION=4.1.0-abc\nA=aa\nB=\nrun it\nV=mac-1\nC=cc\n"; got != want {
		t.Errorf("拼出来的是：\n%s", got)
	}
	if strings.Join(asked, " ") != "linux-amd64 linux-arm64 darwin-arm64" {
		t.Errorf("问了哪几种：%v", asked)
	}
}
