// common/crypto/keyring.go
// 密钥环：当前密钥负责加密，旧密钥只用于解密（轮换密钥时，已存数据在重新加密前仍能读出）
package crypto

import (
	"errors"
	"strings"
)

// KeyUsed 一段已存储的值是用哪把密钥加密的
type KeyUsed int

const (
	// KeyUsedNone 空值，或没有 enc: 前缀的历史明文
	KeyUsedNone KeyUsed = iota
	// KeyUsedPrimary 当前密钥
	KeyUsedPrimary
	// KeyUsedPrevious 旧密钥：应当用当前密钥重新加密
	KeyUsedPrevious
)

// ErrUndecryptable 当前密钥与所有旧密钥都解不开（密钥丢失或数据损坏）
var ErrUndecryptable = errors.New("no configured key can decrypt the value")

// Keyring 当前密钥 + 只用于解密的旧密钥
type Keyring struct {
	primary  *Encryptor
	previous []*Encryptor
}

// NewKeyring 创建密钥环。primary 必填；previous 里的空值与 primary 相同的值会被忽略
func NewKeyring(primary string, previous ...string) (*Keyring, error) {
	if primary == "" {
		return nil, errors.New("primary encryption key cannot be empty")
	}
	primaryEnc, err := NewEncryptor(primary)
	if err != nil {
		return nil, err
	}
	k := &Keyring{primary: primaryEnc}
	seen := map[string]bool{primary: true}
	for _, secret := range previous {
		if secret == "" || seen[secret] {
			continue
		}
		seen[secret] = true
		enc, err := NewEncryptor(secret)
		if err != nil {
			return nil, err
		}
		k.previous = append(k.previous, enc)
	}
	return k, nil
}

// Encrypt 用当前密钥加密
func (k *Keyring) Encrypt(plaintext string) (string, error) {
	return k.primary.Encrypt(plaintext)
}

// Decrypt 依次用当前密钥、旧密钥解密；没有 enc: 前缀的值按历史明文原样返回
func (k *Keyring) Decrypt(value string) (string, error) {
	plaintext, _, err := k.DecryptWithKeyInfo(value)
	return plaintext, err
}

// DecryptWithKeyInfo 同 Decrypt，并说明用的是哪一把密钥（重新加密时据此判断）
func (k *Keyring) DecryptWithKeyInfo(value string) (string, KeyUsed, error) {
	if value == "" || !strings.HasPrefix(value, encryptedPrefix) {
		return value, KeyUsedNone, nil
	}
	if plaintext, err := k.primary.Decrypt(value); err == nil {
		return plaintext, KeyUsedPrimary, nil
	}
	for _, enc := range k.previous {
		if plaintext, err := enc.Decrypt(value); err == nil {
			return plaintext, KeyUsedPrevious, nil
		}
	}
	return "", KeyUsedNone, ErrUndecryptable
}
