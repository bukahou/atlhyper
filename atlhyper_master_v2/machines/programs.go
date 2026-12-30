package machines

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

// 主控带着外面的机器用的程序（atlhyper-agent），机器从主控下载，不用连外网。每种架构一份，gzip 压缩着，与主控同一次编译、同一个版本，
// 旁边放着它的发布说明（common/agentrelease）：什么时候的、签过名没有。
// 放在主控镜像里（deploy/docker/Dockerfile.controller）；直接 go run 起来的主控没有带，安装脚本会说清楚。

// ProgramArchs 带着哪几种架构的：外面的机器可以与主控跑在不同的架构上
var ProgramArchs = []string{"amd64", "arm64"}

// programsDir 放在哪，相对工作目录（与 data/ 一样）
const programsDir = "machine-agent"

// ProgramFile 一种架构的那一份叫什么；下载的地址是 /machines/ 加上它
func ProgramFile(arch string) string { return machine.ProgramFile(arch) }

// Programs 这个主控带着的那几份
var Programs = newProgramStore(programsDir)

type programStore struct {
	dir      string
	sums     func() map[string]string  // 架构 → 压缩包的 sha256；没有带的不在里面
	releases func() map[string]Carried // 架构 → 它的发布说明；没有带的不在里面
}

// Carried 主控带着的一份程序
type Carried struct {
	Version string
	Built   time.Time // 什么时候的；没有写发布说明的（本地构建的镜像）为零值，说不出新旧
	Signed  bool      // 签过名，机器认：能从网页更新
}

func newProgramStore(dir string) *programStore {
	return newProgramStoreWith(dir, agentrelease.TrustedKeys)
}

func newProgramStoreWith(dir string, trusted func() agentrelease.Keys) *programStore {
	p := &programStore{dir: dir}
	p.releases = sync.OnceValue(func() map[string]Carried {
		out := map[string]Carried{}
		for arch := range p.sums() {
			out[arch] = readCarried(p.ReleasePath(arch), trusted())
		}
		return out
	})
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

// readCarried 没有发布说明、写坏了的，只说得出与主控同一版
func readCarried(file string, trusted agentrelease.Keys) Carried {
	content, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Carried{Version: buildinfo.Version()}
	}
	var release agentrelease.Release
	if err == nil {
		release, err = agentrelease.Parse(content)
	}
	if err != nil {
		log.Warn("外面的机器用的程序的发布说明读不了，不能从网页更新", "file", file, "err", err)
		return Carried{Version: buildinfo.Version()}
	}
	err = trusted.Verify(release)
	if errors.Is(err, agentrelease.ErrSignature) {
		log.Warn("外面的机器用的程序的签名不是信得过的那一把签的，不能从网页更新", "file", file)
	}
	return Carried{Version: release.Version, Built: release.Built, Signed: err == nil}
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

// ReleasePath 一种架构的那一份的发布说明在哪；可以没有
func (p *programStore) ReleasePath(arch string) string {
	return filepath.Join(p.dir, machine.ReleaseFile(arch))
}

// Carried 带着的一种架构的那一份；没有带时 ok 为假
func (p *programStore) Carried(arch string) (c Carried, ok bool) {
	c, ok = p.releases()[arch]
	return c, ok
}

// Any 随便哪一种架构的：几种是一起构建的，哪一版、签没签都一样
func (p *programStore) Any() (c Carried, ok bool) {
	for _, arch := range ProgramArchs {
		if c, ok = p.Carried(arch); ok {
			return c, true
		}
	}
	return Carried{}, false
}

// Version 带着的是哪一版；一份都没有带时为空
func (p *programStore) Version() string {
	c, _ := p.Any()
	return c.Version
}
