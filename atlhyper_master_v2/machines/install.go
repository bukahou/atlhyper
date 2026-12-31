package machines

import (
	"bytes"
	_ "embed"
	"sync"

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

// macPartHere 安装脚本里的这一行换成它的内容
const macPartHere = "@install-mac.sh@\n"

// runCommandHere 安装脚本里的这一行换成 atlhyper-run 的内容
const runCommandHere = "@atlhyper-run.sh@\n"

// InstallScript 安装脚本的内容，写着这个主控带着的程序是哪一版、校验和是多少。谁都能取：里面没有凭证，也没有这一套的地址与名字，都由命令里带
var InstallScript = sync.OnceValue(func() []byte { return installScript(buildinfo.Version(), Programs.sums()) })

func installScript(version string, sums map[machine.Platform]string) []byte {
	script := bytes.Replace(installTemplate, []byte(runCommandHere), runCommand, 1)
	script = bytes.Replace(script, []byte(macPartHere), macPart, 1)
	script = bytes.Replace(script, []byte("@version@"), []byte(version), 1)
	for _, platform := range ProgramPlatforms {
		script = bytes.Replace(script, []byte("@sha256-"+platform.String()+"@"), []byte(sums[platform]), 1)
	}
	return script
}
