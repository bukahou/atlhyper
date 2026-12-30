package agentrelease

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func sample() Release {
	return Release{Version: "dev-1a2b3c4", OS: "linux", Arch: "amd64", Built: time.Unix(1767088800, 0).UTC(), Size: 1234, SHA256: strings.Repeat("ab", 32)}
}

func newKeyPair(t *testing.T) (Keys, func(Release) Release) {
	t.Helper()
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	keys, err := ParseKeys("# 一把\n\nfirst " + public + "\n")
	if err != nil || len(keys) != 1 {
		t.Fatalf("%v %v", keys, err)
	}
	key, err := ParsePrivateKey(private + "\n")
	if err != nil || !keys.Has(key) {
		t.Fatalf("私钥与公钥不是一对：%v", err)
	}
	return keys, func(r Release) Release {
		signed, err := r.SignedWith(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
}

func TestRelease_SignedAndReadBack(t *testing.T) {
	keys, sign := newKeyPair(t)
	got, err := Parse(sign(sample()).Encode())
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.Verify(got); err != nil {
		t.Error(err)
	}
	got.signature = nil
	if want := sample(); got.statement() != want.statement() {
		t.Errorf("读回来不一样：%+v", got)
	}
	plain, err := Parse(sample().Encode())
	if err != nil || plain.Signed() || !errors.Is(keys.Verify(plain), ErrUnsigned) {
		t.Errorf("没有签名的也读得了，只是不认：%v", err)
	}
}

// 签名盖着每一项：改了哪一项都不认；别的钥匙签的不认；一把信得过的都没有时谁的都不认
func TestVerify_CoversEveryField(t *testing.T) {
	keys, sign := newKeyPair(t)
	signed := string(sign(sample()).Encode())
	for old, changed := range map[string]string{
		"version=dev-1a2b3c4": "version=dev-0000000", "os=linux": "os=darwin", "arch=amd64": "arch=arm64",
		"built=1767088800": "built=1767088801", "size=1234": "size=1235", "sha256=ab": "sha256=ac",
	} {
		r, err := Parse([]byte(strings.Replace(signed, old, changed, 1)))
		if err != nil || strings.Replace(signed, old, changed, 1) == signed {
			t.Fatalf("%s：%v", changed, err)
		}
		if !errors.Is(keys.Verify(r), ErrSignature) {
			t.Errorf("改成 %s 还认", changed)
		}
	}
	others, _ := newKeyPair(t)
	r, _ := Parse([]byte(signed))
	if !errors.Is(others.Verify(r), ErrSignature) || !errors.Is(Keys(nil).Verify(r), ErrSignature) {
		t.Error("不是信得过的那一把签的也认")
	}
	if both := append(others, keys...); both.Verify(r) != nil {
		t.Error("两把并存时，其中一把签的要认")
	}
}

// 只认一种写法：多一个字、换一个顺序、多一行，都不是一份说明
func TestParse_OneSpellingOnly(t *testing.T) {
	_, sign := newKeyPair(t)
	signed := string(sign(sample()).Encode())
	for name, text := range map[string]string{
		"空的": "", "别的东西": "hello\n", "多一行": signed + "more=1\n", "少最后的换行": strings.TrimSuffix(signed, "\n"),
		"签名后面多几个字": strings.TrimSuffix(signed, "\n") + "=\n", "没有写时刻": strings.Replace(signed, "built=1767088800", "built=0", 1),
		"数前面多个零": strings.Replace(signed, "size=1234", "size=01234", 1), "校验和大写": strings.Replace(signed, "sha256=ab", "sha256=AB", 1),
		"大得不像话": strings.Replace(signed, "size=1234", "size=99999999999", 1), "版本里有空格": strings.Replace(signed, "dev-1a2b3c4", "dev 1", 1),
		"换行是 CRLF": strings.ReplaceAll(signed, "\n", "\r\n"), "很长": signed + strings.Repeat("x", MaxEncoded),
		"换了顺序": strings.Replace(strings.Replace(signed, "os=linux\n", "", 1), "arch=amd64\n", "arch=amd64\nos=linux\n", 1),
	} {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s：当成了一份说明", name)
		}
	}
}

// 编进程序的那几把写得对：写坏了的一把都不认，从网页更新就悄悄没有了
func TestTrustedKeys_AreKeys(t *testing.T) {
	keys, err := ParseKeys(trustedKeys)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != len(TrustedKeys()) {
		t.Error("编在程序里的与读出来的不一样多")
	}
	for _, bad := range []string{"first", "first abc", "first " + strings.Repeat("A", 44) + " more"} {
		if _, err := ParseKeys(bad); err == nil {
			t.Errorf("%q 当成了一把公钥", bad)
		}
	}
}

func TestParsePrivateKey_DoesNotRepeatIt(t *testing.T) {
	private, public, _ := NewKey()
	for _, bad := range []string{"", public, strings.TrimPrefix(private, privatePrefix), private[:len(private)-4]} {
		_, err := ParsePrivateKey(bad)
		if err == nil {
			t.Error("不是私钥的也收")
		} else if bad != "" && strings.Contains(err.Error(), bad) {
			t.Error("报错里带着内容")
		}
	}
}
