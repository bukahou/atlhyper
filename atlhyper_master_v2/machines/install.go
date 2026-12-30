package machines

import (
	"bytes"
	_ "embed"
	"sync"

	"AtlHyper/common/buildinfo"
)

//go:embed install.sh
var installTemplate []byte

// runCommand 给 cron 里的脚本用的小命令，装到机器上叫 atlhyper-run
//
//go:embed atlhyper-run.sh
var runCommand []byte

// runCommandHere 安装脚本里的这一行换成 atlhyper-run 的内容
const runCommandHere = "@atlhyper-run.sh@\n"

// InstallScript 安装脚本的内容，写着这个主控带着的程序是哪一版、校验和是多少。谁都能取：里面没有凭证，也没有这一套的地址与名字，都由命令里带
var InstallScript = sync.OnceValue(func() []byte { return installScript(buildinfo.Version(), Programs.sums()) })

func installScript(version string, sums map[string]string) []byte {
	script := bytes.Replace(installTemplate, []byte(runCommandHere), runCommand, 1)
	script = bytes.Replace(script, []byte("@version@"), []byte(version), 1)
	for _, arch := range ProgramArchs {
		script = bytes.Replace(script, []byte("@sha256-"+arch+"@"), []byte(sums[arch]), 1)
	}
	return script
}
