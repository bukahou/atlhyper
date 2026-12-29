package machines

import _ "embed"

//go:embed install.sh
var installScript []byte

// InstallScript 安装脚本的内容。谁都能取：里面没有凭证，也没有这一套的地址与名字，都由命令里带
func InstallScript() []byte { return installScript }
