package machines

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sync"

	"AtlHyper/common/buildinfo"
)

// 主控带着外面的机器用的程序（atlhyper-agent），机器从主控下载，不用连外网。每种架构一份，gzip 压缩着，与主控同一次编译、同一个版本。
// 放在主控镜像里（deploy/docker/Dockerfile.controller）；直接 go run 起来的主控没有带，安装脚本会说清楚。

// ProgramArchs 带着哪几种架构的：外面的机器可以与主控跑在不同的架构上
var ProgramArchs = []string{"amd64", "arm64"}

// programsDir 放在哪，相对工作目录（与 data/ 一样）
const programsDir = "machine-agent"

// ProgramFile 一种架构的那一份叫什么；下载的地址是 /machines/ 加上它
func ProgramFile(arch string) string { return "atlhyper-agent-linux-" + arch + ".gz" }

// Programs 这个主控带着的那几份
var Programs = newProgramStore(programsDir)

type programStore struct {
	dir  string
	sums func() map[string]string // 架构 → 压缩包的 sha256；没有带的不在里面
}

func newProgramStore(dir string) *programStore {
	p := &programStore{dir: dir}
	p.sums = sync.OnceValue(func() map[string]string {
		sums := map[string]string{}
		for _, arch := range ProgramArchs {
			if sum, err := sha256Of(p.Path(arch)); err == nil {
				sums[arch] = sum
			} else {
				log.Warn("没有带外面的机器用的程序，这种架构的机器装不上", "arch", arch, "err", err)
			}
		}
		return sums
	})
	return p
}

func sha256Of(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Path 一种架构的那一份在哪
func (p *programStore) Path(arch string) string { return filepath.Join(p.dir, ProgramFile(arch)) }

// Version 带着的是哪一版；一份都没有带时为空
func (p *programStore) Version() string {
	if len(p.sums()) == 0 {
		return ""
	}
	return buildinfo.Version()
}
