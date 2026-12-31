package replace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

var log = logger.Module("Replace")

const (
	// proveWithin 新的最多用多久证明自己：起来、连上主控、读到第一次、送到。平时二三十秒
	proveWithin = 3 * time.Minute
	lookEvery   = time.Second
)

// service 平时跑着的那个服务
type service interface {
	// Restart 停下、再用现在的程序起来；停下时它把手里那一批送完
	Restart(ctx context.Context) error
	// Exited 起来以后自己退出了
	Exited(ctx context.Context) (bool, error)
}

// installed 装着的这一版
type installed struct {
	version  string
	built    time.Time // 说不出时为零值
	os, arch string
}

type replacer struct {
	places    Places
	keys      agentrelease.Keys
	installed installed
	service   service
	within    time.Duration
	every     time.Duration
	reached   func(point string) // 测试在各处「断电」用
}

// Run 由 systemd 起（安装脚本写的 atlhyper-machine-update.path 与 .service），Mac 上由 launchd 起（同名的 .plist）：
// 有请求就换，换到一半停过的换回来，都没有就什么也不做
func Run(ctx context.Context) error { return newReplacer(runtime.GOOS).run(ctx) }

func newReplacer(system string) *replacer {
	r := &replacer{places: Installed, keys: agentrelease.TrustedKeys(), service: systemdService{AgentUnit}, within: proveWithin, every: lookEvery,
		installed: installed{version: buildinfo.Version(), built: buildinfo.Built(), os: system, arch: runtime.GOARCH}}
	if system == machine.SystemMac {
		r.places, r.service = InstalledOnMac, newLaunchdService()
	}
	return r
}

func (r *replacer) at(point string) {
	if r.reached != nil {
		r.reached(point)
	}
}

func (r *replacer) run(ctx context.Context) error {
	_, err := os.Lstat(r.places.Request())
	requested := err == nil
	if err := os.Remove(r.places.Request()); err != nil && requested { // 先拿掉：留着的话会一直起这一段
		return err
	}
	if _, err := os.Lstat(r.places.Trying()); err == nil {
		return r.resume(ctx)
	}
	if !requested {
		return nil
	}
	release, reason := r.takeIn()
	if reason != "" {
		log.Warn("没有换", "reason", reason, "version", release.Version)
		return errors.Join(drop(r.places.next()), r.conclude(Record{Result: ResultKept, Reason: reason, Version: release.Version}))
	}
	log.Info("换程序", "from", r.installed.version, "to", release.Version)
	return r.swap(ctx, release.Version)
}

// takeIn 把下载好的拷进来、核对；reason 不为空就是不换。返回的说明在签名对得上之后才有内容
func (r *replacer) takeIn() (agentrelease.Release, machine.UpdateReason) {
	content, err := readPlain(r.places.DownloadedRelease(), agentrelease.MaxEncoded)
	if err != nil {
		return agentrelease.Release{}, machine.ReasonDamaged
	}
	release, err := agentrelease.Parse(content)
	if err != nil {
		return agentrelease.Release{}, machine.ReasonDamaged
	}
	if reason := Judge(r.keys, release, r.installed.os, r.installed.arch, r.installed.built); reason != "" {
		return agentrelease.Release{}, reason
	}
	r.at("核对完说明")
	return release, r.copyIn(release)
}

// Judge 这一份发布说明能不能换上；reason 不为空就是不能。没有特权的那一边下载之前也先看一遍，省得白下载：换不换只以 root 这一边的为准
func Judge(keys agentrelease.Keys, release agentrelease.Release, os, arch string, builtNow time.Time) machine.UpdateReason {
	switch err := keys.Verify(release); {
	case errors.Is(err, agentrelease.ErrUnsigned):
		return machine.ReasonUnsigned
	case err != nil:
		return machine.ReasonSignature
	case release.OS != os, release.Arch != arch:
		return machine.ReasonPlatform
	case builtNow.IsZero():
		return machine.ReasonUnproven
	case !release.Built.After(builtNow):
		return machine.ReasonOlder
	}
	return ""
}

// copyIn 拷进只有 root 写得了的地方，再核对拷好的这一份。放在 bin 里：带 SELinux 的系统按所在的目录定能不能当程序跑
func (r *replacer) copyIn(release agentrelease.Release) machine.UpdateReason {
	from, err := openPlain(r.places.DownloadedProgram())
	if err != nil {
		return machine.ReasonDamaged
	}
	defer from.Close()
	if err := drop(r.places.next()); err != nil {
		return failed("清掉上一次拷进来的", err)
	}
	to, err := os.OpenFile(r.places.next(), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return failed("拷进来", err)
	}
	defer to.Close()
	copied, err := io.Copy(to, io.LimitReader(from, release.Size+1))
	if err == nil {
		err = to.Sync()
	}
	if err != nil {
		return failed("拷进来", err)
	}
	r.at("拷完")
	sum := sha256.New()
	if _, err := to.Seek(0, io.SeekStart); err != nil {
		return failed("读拷好的", err)
	}
	if _, err := io.Copy(sum, to); err != nil {
		return failed("读拷好的", err)
	}
	if copied != release.Size || hex.EncodeToString(sum.Sum(nil)) != release.SHA256 {
		return machine.ReasonDamaged
	}
	if err := errors.Join(to.Chmod(0o755), to.Sync()); err != nil {
		return failed("让它能跑", err)
	}
	return ""
}

func failed(doing string, err error) machine.UpdateReason {
	log.Error("没有换上："+doing, "err", err)
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return machine.ReasonNoSpace
	}
	return machine.ReasonReplace
}

// swap 换上、重启、看成不成。任何一处断了电，用着的都是完整的一份：先记下在换，再给现在这一份另起一个名字，再把新的改名过去
func (r *replacer) swap(ctx context.Context, version string) error {
	if err := putFile(r.places.Trying(), r.stamped(Record{Result: ResultTrying, Version: version}).encode()); err != nil {
		return r.giveUp(ctx, version, failed("记下在换", err))
	}
	r.at("记下在换")
	err := drop(r.places.previous())
	if err == nil {
		err = os.Link(r.places.Program(), r.places.previous())
	}
	if err == nil {
		err = errors.Join(syncDir(filepath.Dir(r.places.Program())), drop(r.places.scriptNote())) // 安装脚本记着的那一份：留着的话，它会以为不用换
	}
	r.at("留好原来的")
	if err == nil {
		err = move(r.places.next(), r.places.Program())
	}
	if err != nil {
		return r.giveUp(ctx, version, failed("换上", err))
	}
	r.at("换上了")
	if err := os.Remove(r.places.Healthy()); err != nil && !errors.Is(err, fs.ErrNotExist) { // 以前换上同一版时说的，不能算成这一次的
		log.Warn("上一次说成了的没有删掉", "err", err)
	}
	if err := r.service.Restart(ctx); err != nil {
		log.Error("重启不了", "err", err)
		return r.giveUp(ctx, version, machine.ReasonReplace)
	}
	r.at("重启了")
	if reason := r.prove(ctx, version); reason != "" {
		return r.giveUp(ctx, version, reason)
	}
	r.at("成了")
	log.Info("换好了", "version", version)
	return r.conclude(Record{Result: ResultOK, Version: version})
}

// prove 等新的证明自己；reason 不为空就是没有
func (r *replacer) prove(ctx context.Context, version string) machine.UpdateReason {
	deadline := time.Now().Add(r.within)
	for time.Now().Before(deadline) {
		if said, err := readPlain(r.places.Healthy(), maxRecord); err == nil && strings.TrimSpace(string(said)) == version {
			return ""
		}
		if exited, err := r.service.Exited(ctx); err != nil {
			log.Warn("问不到服务现在怎样", "err", err)
		} else if exited {
			return machine.ReasonExited
		}
		select {
		case <-ctx.Done():
			return machine.ReasonInterrupted
		case <-time.After(r.every):
		}
	}
	return machine.ReasonNotReaching
}

// resume 上一次换到一半停了。已经说成了的收拾完；别的一律换回来，⛔ 不接着试：断电可能就是新的引起的
func (r *replacer) resume(ctx context.Context) error {
	trying, err := ReadRecord(r.places.Trying())
	if err == nil && trying.Result != ResultTrying {
		return r.settle()
	}
	log.Warn("上一次换到一半停了，换回原来的", "version", trying.Version)
	return errors.Join(r.giveUp(ctx, trying.Version, machine.ReasonInterrupted), r.service.Restart(ctx)) // 跑着的可能还是新的那一份
}

// giveUp 换回原来的那一份。没有换上去过的，用着的就是它，不用重启
func (r *replacer) giveUp(ctx context.Context, version string, reason machine.UpdateReason) error {
	if err := drop(r.places.next()); err != nil { // 先腾出地方：磁盘满了时，下面连怎样了都写不下
		log.Warn("拷进来的没有删掉", "err", err)
	}
	current, err := os.Stat(r.places.Program())
	previous, err2 := os.Stat(r.places.previous())
	swapped := err2 == nil && (err != nil || !os.SameFile(current, previous))
	if err2 != nil && !errors.Is(err2, fs.ErrNotExist) {
		return err2
	}
	if swapped {
		if err := move(r.places.previous(), r.places.Program()); err != nil {
			return err // 留着 Trying：下一次起来再试
		}
		r.at("换回来了")
		log.Warn("换回原来的那一份", "version", version, "reason", reason)
	}
	err = r.conclude(Record{Result: ResultKept, Reason: reason, Version: version})
	if swapped {
		err = errors.Join(err, r.service.Restart(context.WithoutCancel(ctx)))
	}
	return err
}

// conclude 写下怎样了。写进 Trying 那一刻就定了：之后断了电，起来只收拾，不再改主意
func (r *replacer) conclude(record Record) error {
	if err := putFile(r.places.Trying(), r.stamped(record).encode()); err != nil {
		return err
	}
	r.at("写下怎样了")
	return r.settle()
}

// settle 收拾：用不着的两份删掉，记录改名成 Outcome
func (r *replacer) settle() error {
	err := errors.Join(drop(r.places.next()), drop(r.places.previous()))
	r.at("收拾")
	return errors.Join(err, move(r.places.Trying(), r.places.Outcome()))
}

func (r *replacer) stamped(record Record) Record {
	record.From, record.At = r.installed.version, time.Now()
	return record
}
