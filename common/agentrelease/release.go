// Package agentrelease 外面的机器用的程序（atlhyper-agent）的发布说明：是哪一版、给哪一种机器、校验和是多少，与发布时签的名。
// 安装脚本另有一份（script.go），用同一把钥匙签，第一行不同。
//
// 说明由构建镜像时写好（tools/agentrelease），与程序一起放在主控的镜像里。几处读它：
//
//	主控                     说得出带着的是哪一版、签过没有（atlhyper_master_v2/machines）
//	机器上平时跑着的 Agent    下载之前先看（atlhyper_agent/outside）
//	机器上换程序的那一小段    有 root，只认签名（atlhyper_agent/replace）
//	机器上再跑一次安装脚本    同上，认的是脚本的那一份（atlhyper_agent/reinstall）
//
// 签名用 Ed25519。公钥编在程序里（keys.txt），私钥只在流水线里：主控被人控制了，也拿不出别的程序让机器换上。
package agentrelease

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// title 第一行：别的地方用同一把钥匙签的东西，当不成一份发布说明
	title = "atlhyper-agent release 1"
	// MaxEncoded 一份说明最多多大
	MaxEncoded = 2 << 10
	// MaxProgram 一个程序最多多大
	MaxProgram = 512 << 20
)

var (
	// ErrMalformed 不是一份发布说明，或写法不对
	ErrMalformed = errors.New("读不懂这份发布说明")
	// ErrUnsigned 没有签名
	ErrUnsigned = errors.New("这一版没有签名")
	// ErrSignature 有签名，但不是信得过的哪一把签的，或签过之后改过
	ErrSignature = errors.New("签名对不上")
)

// Release 一份发布说明
type Release struct {
	Version  string // 与主控的镜像标签相同
	OS, Arch string
	// Built 这一版的时刻：构建所用的那个提交的。只有比装着的那一版晚的才换
	Built  time.Time
	Size   int64  // 程序（没有压缩的）多大
	SHA256 string // 程序（没有压缩的）的校验和，十六进制

	signature []byte
}

// statement 签名签的那几行
func (r Release) statement() string {
	return fmt.Sprintf("%s\nversion=%s\nos=%s\narch=%s\nbuilt=%d\nsize=%d\nsha256=%s\n", title, r.Version, r.OS, r.Arch, r.Built.Unix(), r.Size, r.SHA256)
}

func (r Release) signedBy() []byte { return r.signature }

// Encode 写成几行「键=值」，签过名的最后多一行
func (r Release) Encode() []byte { return encode(r) }

// Signed 有没有签名；对不对另看 Keys.Verify
func (r Release) Signed() bool { return len(r.signature) > 0 }

// Parse 读回来。只认 Encode 写得出来的那一种写法：同一份说明没有第二种写法，签名之外的地方藏不了东西
func Parse(content []byte) (Release, error) {
	values, err := readStatement(content, title, 6)
	if err != nil {
		return Release{}, err
	}
	r := Release{Version: values.text["version"], OS: values.text["os"], Arch: values.text["arch"], SHA256: values.text["sha256"], Built: values.built, Size: values.size, signature: values.signature}
	if r.check() != nil || !bytes.Equal(r.Encode(), content) {
		return Release{}, ErrMalformed
	}
	return r, nil
}

func (r Release) check() error {
	if !isWord(r.Version) || !isWord(r.OS) || !isWord(r.Arch) {
		return fmt.Errorf("%w：版本、系统、架构只能是字母、数字与 . _ + -", ErrMalformed)
	}
	return checkFile(r.Built, r.Size, MaxProgram, r.SHA256)
}

// Statement 一份签得了名的说明：Release 或 Script。各有各的第一行，签名连着第一行一起签
type Statement interface {
	statement() string
	signedBy() []byte
}

func encode(s Statement) []byte {
	text := s.statement()
	if signature := s.signedBy(); len(signature) > 0 {
		text += "signature=" + base64.StdEncoding.EncodeToString(signature) + "\n"
	}
	return []byte(text)
}

// statementValues 一份说明拆开的样子：两种都有的几样读好了，别的在 text 里
type statementValues struct {
	text      map[string]string
	built     time.Time
	size      int64
	signature []byte
}

// readStatement 第一行是 title、后面 lines 行「键=值」、可以再多一行签名的。写法严不严由读的人再与 Encode 比一次
func readStatement(content []byte, title string, lines int) (statementValues, error) {
	if len(content) > MaxEncoded {
		return statementValues{}, ErrMalformed
	}
	all := strings.Split(string(content), "\n") // 最后一行后面还有换行，多出一个空的
	if len(all) != lines+2 && len(all) != lines+3 || all[0] != title {
		return statementValues{}, ErrMalformed
	}
	values := map[string]string{}
	for _, line := range all[1:] {
		key, value, _ := strings.Cut(line, "=")
		values[key] = value
	}
	built, err := strconv.ParseInt(values["built"], 10, 64)
	size, err2 := strconv.ParseInt(values["size"], 10, 64)
	signature, err3 := base64.StdEncoding.Strict().DecodeString(values["signature"])
	if errors.Join(err, err2, err3) != nil {
		return statementValues{}, ErrMalformed
	}
	return statementValues{text: values, built: time.Unix(built, 0).UTC(), size: size, signature: signature}, nil
}

// checkFile 两种说明都有的几样
func checkFile(built time.Time, size, most int64, sha string) error {
	sum, err := hex.DecodeString(sha)
	switch {
	case built.Unix() <= 0:
		return fmt.Errorf("%w：没有写是什么时候的", ErrMalformed)
	case size <= 0, size > most:
		return fmt.Errorf("%w：有 %d 字节", ErrMalformed, size)
	case err != nil, len(sum) != 32, hex.EncodeToString(sum) != sha:
		return fmt.Errorf("%w：校验和不对", ErrMalformed)
	}
	return nil
}

func isWord(s string) bool {
	return s != "" && len(s) <= 64 && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._+-", r))
	})
}

// SignedWith 签上名
func (r Release) SignedWith(key ed25519.PrivateKey) (Release, error) {
	if err := r.check(); err != nil {
		return Release{}, err
	}
	r.signature = ed25519.Sign(key, []byte(r.statement()))
	return r, nil
}
