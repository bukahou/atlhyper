package agentrelease

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

//go:embed keys.txt
var trustedKeys string

// Keys 信得过的几把公钥
type Keys []ed25519.PublicKey

// TrustedKeys 编在程序里的那几把；一把都没有时谁签的都不认。keys.txt 由测试核对写得对不对，写坏了的一把都不认
var TrustedKeys = sync.OnceValue(func() Keys {
	keys, err := ParseKeys(trustedKeys)
	if err != nil {
		return nil
	}
	return keys
})

// ParseKeys 读 keys.txt 那样的几行
func ParseKeys(text string) (Keys, error) {
	var keys Keys
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 2 {
			return nil, fmt.Errorf("%q 不是「名字 公钥」", strings.TrimSpace(line))
		}
		key, err := base64.StdEncoding.DecodeString(fields[1])
		if err != nil || len(key) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%s 那一把不是公钥", fields[0])
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// Verify 是其中一把签的、签过之后没有改过
func (k Keys) Verify(s Statement) error {
	_, err := k.Signer(s)
	return err
}

// Signer 是其中哪一把签的（IDs 里的一个）；哪一把都不是、没有签名的返回错误
func (k Keys) Signer(s Statement) (string, error) {
	signature := s.signedBy()
	if len(signature) == 0 {
		return "", ErrUnsigned
	}
	statement := []byte(s.statement())
	for _, key := range k {
		if ed25519.Verify(key, statement, signature) {
			return idOf(key), nil
		}
	}
	return "", ErrSignature
}

// IDs 各把的短名字，只用来说「认得哪几把」；核对签名用的是整把公钥
func (k Keys) IDs() []string {
	ids := make([]string, len(k))
	for i, key := range k {
		ids[i] = idOf(key)
	}
	return ids
}

func idOf(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:8])
}

// Has 认不认这把私钥签的
func (k Keys) Has(private ed25519.PrivateKey) bool {
	return slices.ContainsFunc(k, func(key ed25519.PublicKey) bool { return key.Equal(private.Public()) })
}

// privatePrefix 私钥的固定开头：一眼认得出是什么，贴错了别的东西当场说得出来
const privatePrefix = "atlhyper-agent-private-key:"

var errPrivateKey = errors.New("这不是 tools/agentrelease new-key 生成的私钥")

// NewKey 生成一把：私钥写成一行，公钥是 keys.txt 里的那一段
func NewKey() (private, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return privatePrefix + base64.StdEncoding.EncodeToString(priv.Seed()), base64.StdEncoding.EncodeToString(pub), nil
}

// ParsePrivateKey 读 NewKey 写的那一行。出错时不带着内容
func ParsePrivateKey(text string) (ed25519.PrivateKey, error) {
	encoded, ok := strings.CutPrefix(strings.TrimSpace(text), privatePrefix)
	seed, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(seed) != ed25519.SeedSize {
		return nil, errPrivateKey
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
