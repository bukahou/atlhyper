package agentrelease

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

// 安装脚本的说明。脚本用 root 跑，又写着程序的校验和：装着的程序核对过它再跑（atlhyper_agent/reinstall），它下载的程序也就跟着核对了

const (
	// scriptTitle 第一行：与程序的发布说明用同一把钥匙签，两种不能互相顶替
	scriptTitle = "atlhyper-machine install script 1"
	// MaxScript 一份脚本最多多大
	MaxScript = 1 << 20
)

// Script 一份安装脚本的说明
type Script struct {
	Version string // 与主控的镜像标签相同
	// Built 这一版的时刻：构建所用的那个提交的。比装着的程序早的不跑
	Built  time.Time
	Size   int64
	SHA256 string // 十六进制

	signature []byte
}

// DescribeScript 给一份脚本写说明，还没有签名
func DescribeScript(version string, built time.Time, script []byte) Script {
	sum := sha256.Sum256(script)
	return Script{Version: version, Built: built.UTC().Truncate(time.Second), Size: int64(len(script)), SHA256: hex.EncodeToString(sum[:])}
}

// Describes 说的就是这一份，一个字都没有改过
func (s Script) Describes(script []byte) bool {
	sum := sha256.Sum256(script)
	return int64(len(script)) == s.Size && hex.EncodeToString(sum[:]) == s.SHA256
}

func (s Script) statement() string {
	return fmt.Sprintf("%s\nversion=%s\nbuilt=%d\nsize=%d\nsha256=%s\n", scriptTitle, s.Version, s.Built.Unix(), s.Size, s.SHA256)
}

func (s Script) signedBy() []byte { return s.signature }

// Signed 有没有签名；对不对另看 Keys.Verify
func (s Script) Signed() bool { return len(s.signature) > 0 }

// Encode 写成几行「键=值」，签过名的最后多一行
func (s Script) Encode() []byte { return encode(s) }

// ParseScript 读回来。与 Parse 一样，只认 Encode 写得出来的那一种写法
func ParseScript(content []byte) (Script, error) {
	values, err := readStatement(content, scriptTitle, 4)
	if err != nil {
		return Script{}, err
	}
	s := Script{Version: values.text["version"], SHA256: values.text["sha256"], Built: values.built, Size: values.size, signature: values.signature}
	if s.check() != nil || !bytes.Equal(s.Encode(), content) {
		return Script{}, ErrMalformed
	}
	return s, nil
}

func (s Script) check() error {
	if !isWord(s.Version) {
		return fmt.Errorf("%w：版本只能是字母、数字与 . _ + -", ErrMalformed)
	}
	return checkFile(s.Built, s.Size, MaxScript, s.SHA256)
}

// SignedWith 签上名
func (s Script) SignedWith(key ed25519.PrivateKey) (Script, error) {
	if err := s.check(); err != nil {
		return Script{}, err
	}
	s.signature = ed25519.Sign(key, []byte(s.statement()))
	return s, nil
}

// ScriptParts 拼安装脚本用的几份，都在 atlhyper_master_v2/machines：主控编在程序里，签名的工具从源码里读，拼出来的一字不差
type ScriptParts struct {
	Main       []byte // install.sh
	Mac        []byte // install-mac.sh：只在 Mac 上用的那一段
	RunCommand []byte // atlhyper-run.sh：给 cron 里的脚本用的小命令
}

// 主脚本里的这两行换成那两份的内容
const (
	RunCommandHere = "@atlhyper-run.sh@\n"
	MacPartHere    = "@install-mac.sh@\n"
)

var sumHere = regexp.MustCompile(`@sha256-([a-z0-9]+-[a-z0-9]+)@`)

// Compose 拼成给机器的那一份。version 是 Linux 用的程序的版本，macVersion 是 Mac 用的：两种不是一起编的。
// sum 说一种机器（linux-amd64 这样）用的压缩包的校验和，没有带着的为空，脚本会说
func (p ScriptParts) Compose(version, macVersion string, sum func(platform string) string) []byte {
	script := bytes.Replace(p.Main, []byte(RunCommandHere), p.RunCommand, 1)
	script = bytes.Replace(script, []byte(MacPartHere), p.Mac, 1)
	script = bytes.Replace(script, []byte("@version@"), []byte(version), 1)
	script = bytes.Replace(script, []byte("@version-darwin@"), []byte(macVersion), 1)
	return sumHere.ReplaceAllFunc(script, func(here []byte) []byte { return []byte(sum(string(sumHere.FindSubmatch(here)[1]))) })
}
