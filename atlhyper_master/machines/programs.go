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

// 主控带着外面的机器用的程序（atlhyper-agent），机器从主控下载，不用连外网。每种机器一份（系统与架构），gzip 压缩着。Linux 的与主控同一次发布、同一个版本；
// Mac 的在 Mac 上编好、最近的一份，有自己的版本（tools/agentrelease/pick-mac.sh）。
// 旁边放着它的发布说明（common/agentrelease）：什么时候的、签过名没有。
// 放在主控镜像里（deploy/docker/Dockerfile.controller）；直接 go run 起来的主控没有带，安装脚本会说清楚。

// ProgramPlatforms 给哪几种机器带着：外面的机器可以与主控跑在不同的系统、架构上。Mac 的只在流水线里带得上，编它要有 Mac
var ProgramPlatforms = []machine.Platform{{OS: "linux", Arch: "amd64"}, {OS: "linux", Arch: "arm64"}, {OS: machine.SystemMac, Arch: "arm64"}}

// programsDir 放在哪，相对工作目录（与 data/ 一样）
const programsDir = "machine-agent"

// Programs 这个主控带着的那几份
var Programs = newProgramStore(programsDir)

type programStore struct {
	dir      string
	sums     func() map[machine.Platform]string  // 压缩包的 sha256；没有带的不在里面
	releases func() map[machine.Platform]Carried // 它的发布说明；没有带的不在里面
	script   func() carriedScript                // 安装脚本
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
	p.script = sync.OnceValue(func() carriedScript { return p.readScript(trusted()) })
	p.releases = sync.OnceValue(func() map[machine.Platform]Carried {
		out := map[machine.Platform]Carried{}
		for platform := range p.sums() {
			out[platform] = readCarried(p.ReleasePath(platform), trusted())
		}
		return out
	})
	p.sums = sync.OnceValue(func() map[machine.Platform]string {
		sums := map[machine.Platform]string{}
		for _, platform := range ProgramPlatforms {
			if sum, err := sha256Of(p.Path(platform)); err == nil {
				sums[platform] = sum
			} else {
				log.Warn("没有带外面的机器用的程序，这种机器装不上", "platform", platform, "err", err)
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

// Path 给一种机器用的那一份在哪
func (p *programStore) Path(platform machine.Platform) string {
	return filepath.Join(p.dir, platform.ProgramFile())
}

// ReleasePath 它的发布说明在哪；可以没有
func (p *programStore) ReleasePath(platform machine.Platform) string {
	return filepath.Join(p.dir, platform.ReleaseFile())
}

// Carried 带着的、给一种机器用的那一份；没有带时 ok 为假
func (p *programStore) Carried(platform machine.Platform) (c Carried, ok bool) {
	c, ok = p.releases()[platform]
	return c, ok
}

// Any 随便给哪一种机器的，先看 Linux 的：它的两种是一起构建的，哪一版、签没签都一样
func (p *programStore) Any() (c Carried, ok bool) {
	for _, platform := range ProgramPlatforms {
		if c, ok = p.Carried(platform); ok {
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
