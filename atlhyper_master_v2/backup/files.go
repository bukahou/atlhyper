package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

const (
	privateFile = 0o600
	privateDir  = 0o700
)

// spaceReserve 除了要写的，另外给磁盘留的余量：和主控的库在同一个卷上时，写满了主控也写不进去
const spaceReserve = 16 << 20

// contextReader 每读一段看一次要不要停
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// digestFile 文件的大小与 SHA-256
func digestFile(ctx context.Context, path string) (size int64, sum string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	return digest(ctx, f, io.Discard)
}

// copyFileSynced 复制文件并落盘；大小与 SHA-256 按读到的内容算。目标不能已经存在
func copyFileSynced(ctx context.Context, source, target string) (size int64, sum string, err error) {
	in, err := os.Open(source)
	if err != nil {
		return 0, "", err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateFile)
	if err != nil {
		return 0, "", err
	}
	size, sum, err = digest(ctx, in, out)
	if err == nil {
		err = out.Sync()
	}
	return size, sum, errors.Join(err, out.Close())
}

func digest(ctx context.Context, r io.Reader, w io.Writer) (int64, string, error) {
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(w, hash), contextReader{ctx: ctx, r: r})
	if err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(hash.Sum(nil)), nil
}

func writeFileSynced(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateFile)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// syncPath 把文件的内容，或目录里的改名、新建落到盘上（断电后还在）
func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
