package crypto

import (
	"strings"
	"testing"
)

// 测试用占位密钥（⛔ 不是真实密钥）
const (
	testPrimary  = "primary-placeholder-key-not-real-0123456789"
	testPrevious = "previous-placeholder-key-not-real-0123456789"
	testUnknown  = "unknown-placeholder-key-not-real-0123456789"
)

func mustKeyring(t *testing.T, primary string, previous ...string) *Keyring {
	t.Helper()
	k, err := NewKeyring(primary, previous...)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	return k
}

func sealWith(t *testing.T, secret, plaintext string) string {
	t.Helper()
	enc, err := NewEncryptor(secret)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := enc.Encrypt(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func TestNewKeyring_RequiresPrimary(t *testing.T) {
	if _, err := NewKeyring(""); err == nil {
		t.Fatal("没有当前密钥应报错")
	}
}

// 只用当前密钥加密：旧密钥解不开新写入的值
func TestKeyring_EncryptUsesPrimaryOnly(t *testing.T) {
	k := mustKeyring(t, testPrimary, testPrevious)
	sealed, err := k.Encrypt("api-key-placeholder")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, "enc:") {
		t.Fatalf("密文应带 enc: 前缀，得到 %q", sealed)
	}
	if _, err := mustKeyring(t, testPrevious).Decrypt(sealed); err == nil {
		t.Fatal("旧密钥不应能解开新写入的值")
	}
	if got, err := mustKeyring(t, testPrimary).Decrypt(sealed); err != nil || got != "api-key-placeholder" {
		t.Fatalf("当前密钥解密 = (%q, %v)", got, err)
	}
}

// 解密依次试当前密钥与旧密钥，并说明用的是哪一把
func TestKeyring_DecryptWithKeyInfo(t *testing.T) {
	k := mustKeyring(t, testPrimary, testPrevious)
	cases := []struct {
		name     string
		value    string
		want     string
		wantUsed KeyUsed
		wantErr  bool
	}{
		{"空值", "", "", KeyUsedNone, false},
		{"历史明文（无 enc: 前缀）", "plain-placeholder", "plain-placeholder", KeyUsedNone, false},
		{"当前密钥", sealWith(t, testPrimary, "v1"), "v1", KeyUsedPrimary, false},
		{"旧密钥", sealWith(t, testPrevious, "v2"), "v2", KeyUsedPrevious, false},
		{"哪把都解不开", sealWith(t, testUnknown, "v3"), "", KeyUsedNone, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, used, err := k.DecryptWithKeyInfo(c.value)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if got != c.want || used != c.wantUsed {
				t.Errorf("= (%q, %v), want (%q, %v)", got, used, c.want, c.wantUsed)
			}
		})
	}
}

// 旧密钥与当前密钥相同、或为空时忽略：不会把当前密钥加密的值误判成「用了旧密钥」
func TestKeyring_IgnoresBlankAndDuplicatePrevious(t *testing.T) {
	k := mustKeyring(t, testPrimary, "", testPrimary)
	_, used, err := k.DecryptWithKeyInfo(sealWith(t, testPrimary, "v"))
	if err != nil || used != KeyUsedPrimary {
		t.Fatalf("= (%v, %v), want KeyUsedPrimary", used, err)
	}
}
