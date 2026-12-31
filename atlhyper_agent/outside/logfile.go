package outside

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

const (
	// maxLogFile 自己说的话那个文件过了多大就收拾，留最后的 keepLogFile
	maxLogFile  = 5 << 20
	keepLogFile = 1 << 20
	trimEvery   = time.Minute
)

// keepLogSmall 自己说的话写在一个文件里时（Settings.LogFile）不让它一直变大：launchd 只管往后写，从来不收拾。Linux 上归 journald，没有这个文件
func keepLogSmall(ctx context.Context, file string) {
	if file == "" {
		return
	}
	tick := time.NewTicker(trimEvery)
	defer tick.Stop()
	for {
		if err := trimLogFile(file, maxLogFile, keepLogFile); err != nil {
			log.Warn("自己说的话那个文件没有收拾成", "file", file, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// trimLogFile 大过 most 时只留最后 keep 个字节里完整的那几行。⛔ 不换成另一个文件：launchd 给的那一个一直开着，换了就写到没有名字的旧文件里去了
func trimLogFile(file string, most, keep int64) error {
	f, err := os.OpenFile(file, os.O_RDWR|os.O_APPEND, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() <= most {
		return err
	}
	last, err := io.ReadAll(io.NewSectionReader(f, info.Size()-keep, keep))
	if err != nil {
		return err
	}
	if _, whole, ok := bytes.Cut(last, []byte("\n")); ok {
		last = whole
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.Write(last)
	return err
}
