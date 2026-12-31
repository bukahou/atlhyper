package outside

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"syscall"
	"time"

	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/common/agentrelease"
	"AtlHyper/model_v3/machine"
)

// thisPlatform 这台是哪一种机器
var thisPlatform = machine.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}

// fetch 从主控下载程序与它的发布说明，放在自己的目录里；reason 不为空就是没有下载好。
// 这里也核对一遍，省得白下载、白请求：换不换只以有 root 的那一段的为准
func (u *updates) fetch(ctx context.Context) machine.UpdateReason {
	for try := 1; ; try++ {
		reason, again := u.fetchOnce(ctx)
		if reason == "" || !again || try == downloadTries {
			return reason
		}
		select {
		case <-ctx.Done():
			return reason
		case <-time.After(u.again):
		}
	}
}

// fetchOnce again = 再试一次可能就好
func (u *updates) fetchOnce(ctx context.Context) (reason machine.UpdateReason, again bool) {
	ctx, cancel := context.WithTimeout(ctx, downloadWithin)
	defer cancel()
	described, err := u.get(ctx, thisPlatform.ReleaseFile())
	if err != nil {
		return u.failed(err), true
	}
	content, err := io.ReadAll(io.LimitReader(described, agentrelease.MaxEncoded+1))
	described.Close()
	if err != nil {
		return u.failed(err), true
	}
	release, err := agentrelease.Parse(content)
	if err != nil {
		return u.damaged(err), true
	}
	if reason := replace.Judge(u.keys, release, thisPlatform.OS, thisPlatform.Arch, u.built); reason != "" {
		log.Warn("主控给的这一版不能换", "reason", reason)
		return reason, false
	}
	packed, err := u.get(ctx, thisPlatform.ProgramFile())
	if err != nil {
		return u.failed(err), true
	}
	defer packed.Close()
	program, err := gzip.NewReader(packed)
	if err != nil {
		return u.damaged(err), true
	}
	f, err := os.OpenFile(u.places.DownloadedProgram(), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return u.failed(err), true
	}
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(program, release.Size+1)) // 压缩过的可以展开成很大一片：最多只写说明里的那么多
	if err := errors.Join(err, f.Close()); err != nil {
		return u.failed(err), !full(err)
	}
	if size != release.Size || hex.EncodeToString(sum.Sum(nil)) != release.SHA256 {
		return u.damaged(errors.New("与说明里的大小、校验和对不上")), true
	}
	if err := os.WriteFile(u.places.DownloadedRelease(), content, 0o600); err != nil {
		return u.failed(err), !full(err)
	}
	return "", false
}

func full(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

func (u *updates) failed(err error) machine.UpdateReason {
	log.Warn("新的一版没有下载下来", "err", err)
	if full(err) {
		return machine.ReasonNoSpace
	}
	return machine.ReasonDownload
}

func (u *updates) damaged(err error) machine.UpdateReason {
	log.Warn("下载来的不对", "err", err)
	return machine.ReasonDamaged
}

// get 下载不用令牌：谁都取得到，跟着转到别处去时也就带不出去
func (u *updates) get(ctx context.Context, file string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.master.address+machine.ProgramsPath+file, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{}).Do(req) // 时限在 ctx 上
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("主控对 %s 回了 %s", file, resp.Status)
	}
	return resp.Body, nil
}
