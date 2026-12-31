package machines

import (
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

//go:embed install.sh
var installTemplate []byte

// runCommand 给 cron 里的脚本用的小命令，装到机器上叫 atlhyper-run
//
//go:embed atlhyper-run.sh
var runCommand []byte

// macPart 安装脚本里只在 Mac 上用的那一段：与 Linux 同样的几步，换成那边的做法
//
//go:embed install-mac.sh
var macPart []byte

// carriedScript 这个主控给机器的安装脚本
type carriedScript struct {
	content []byte
	// release 它的说明，构建镜像时签的；没有签过、认不得、说的不是这一份的为空：照旧给没有签名的脚本。built 是说明里写的时刻，signer 是哪一把签的
	release []byte
	built   time.Time
	signer  string
}

// InstallScript 安装脚本的内容，写着这个主控带着的程序各是哪一版、校验和是多少。谁都能取：里面没有凭证，也没有这一套的地址与名字，都由命令里带
func InstallScript() []byte { return Programs.script().content }

// InstallScriptRelease 它的说明；没有签过的为空
func InstallScriptRelease() []byte { return Programs.script().release }

// scriptReleasePath 安装脚本的说明在哪；可以没有
func (p *programStore) scriptReleasePath() string {
	return filepath.Join(p.dir, machine.InstallScriptRelease)
}

// readScript 拼好脚本，再看构建镜像时签的说明说的是不是它
func (p *programStore) readScript(trusted agentrelease.Keys) carriedScript {
	mac, _ := p.Carried(machine.PlatformOf(machine.SystemMac, "arm64"))
	out := carriedScript{content: installScript(buildinfo.Version(), mac.Version, p.sums())}
	release, err := os.ReadFile(p.scriptReleasePath())
	if errors.Is(err, fs.ErrNotExist) {
		return out
	}
	var about agentrelease.Script
	var signer string
	if err == nil {
		about, err = agentrelease.ParseScript(release)
	}
	if err == nil {
		signer, err = trusted.Signer(about)
	}
	if err == nil && !about.Describes(out.content) {
		err = errOtherScript
	}
	if err != nil {
		if !errors.Is(err, agentrelease.ErrUnsigned) { // 没有私钥的构建就是这样
			log.Warn("安装脚本的签名用不了，装过的机器要用下载脚本的那条命令", "err", err)
		}
		return out
	}
	out.release, out.built, out.signer = release, about.Built, signer
	return out
}

var errOtherScript = errors.New("签的不是这个主控给的那一份")

// installScript version 是 Linux 用的程序的版本，macVersion 是 Mac 用的：两种不是一起编的
func installScript(version, macVersion string, sums map[machine.Platform]string) []byte {
	carried := map[string]string{}
	for platform, sum := range sums {
		carried[platform.String()] = sum
	}
	parts := agentrelease.ScriptParts{Main: installTemplate, Mac: macPart, RunCommand: runCommand}
	return parts.Compose(version, macVersion, func(platform string) string { return carried[platform] })
}
