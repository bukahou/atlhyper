package namedfiles

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// openChecked 只占住这个文件，不去读它：指到设备、管道时也不会碰到它们。真的是哪一个由内核说，按路径再解析一遍的话中间会被换掉
func openChecked(path string) (*held, error) {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h := &held{file: os.NewFile(uintptr(fd), path)}
	if h.info, err = h.file.Stat(); err == nil {
		h.real, err = os.Readlink(byNumber(h.file))
	}
	if err == nil && h.info.Mode().IsRegular() { // 读不读得了，要真的打开一次才知道
		var try *os.File
		if try, err = os.Open(byNumber(h.file)); err == nil {
			err = try.Close()
		}
	}
	if err != nil {
		_ = h.file.Close()
		return nil, err
	}
	return h, nil
}

// byNumber 顺着它打开的一定是已经打开的那一个
func byNumber(file *os.File) string { return "/proc/self/fd/" + strconv.Itoa(int(file.Fd())) }
