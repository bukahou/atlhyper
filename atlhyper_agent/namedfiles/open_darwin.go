package namedfiles

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Mac 上没有 O_PATH 与 /proc/self/fd，用系统写明的另外三样：
//
//	O_NOFOLLOW_ANY  open(2)：路径里有一层是软链接就打不开。先把软链接解析掉，再照解析好的打开，中间被换成软链接的打不开
//	F_GETPATH       fcntl(2)：打开着的真的是哪一个，由内核说
//	/dev/fd/N       fd(4)：打开它就是 dup 已经打开的那一个，不再按路径去找。读到哪了两边共用，所以每次读都要自己从头指好位置，接收器就是这样读的。
//	                同一个 N 在内核里是全机器共用的一个节点，别的程序也在看自己的那个 N 时会互相打不开：换到没有人用的大号码上，还打不开的再换

// openChecked 设备、管道只看一眼，不打开：打开了才知道是不是的话，已经碰到它们了
func openChecked(path string) (*held, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(real)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return &held{info: info, real: real}, nil
	}
	file, err := openReal(real, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	h := &held{file: file}
	if h.info, err = file.Stat(); err == nil {
		h.real, err = kernelName(file)
	}
	if err == nil && h.info.Sys().(*syscall.Stat_t).Nlink > 1 { // Mac 上谁都能给别人的文件另起一个名字，内核说的可以是其中任何一个
		err = errManyNames
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return h, nil
}

// openReal 解析好的路径，里面不许再有软链接；中间被换成管道时不会卡在打开上
func openReal(real string, mode int) (*os.File, error) {
	return os.OpenFile(real, mode|unix.O_NOFOLLOW_ANY|unix.O_NONBLOCK, 0)
}

// byNumber 顺着它打开的一定是已经打开的那一个
func byNumber(file *os.File) string { return "/dev/fd/" + strconv.Itoa(int(file.Fd())) }

// 给接收器的号码从这一段里随便挑：平常的程序用的都是很小的号码
const lowestNumber, numbers = 1000, 8000

// renumber 换成一个大号码；换不了的（同时开几个文件的上限太低）照用原来的
func renumber(file *os.File) *os.File {
	number, err := unix.FcntlInt(file.Fd(), unix.F_DUPFD_CLOEXEC, lowestNumber+rand.IntN(numbers))
	if err != nil {
		return file
	}
	_ = unix.SetNonblock(number, false) // 只在打开的那一下有用；留着的话文件每长一点都会来叫醒我们
	defer file.Close()
	return os.NewFile(uintptr(number), file.Name())
}

// reaches 接收器顺着 link 打不打得开 h
func reaches(link string, h *held) bool {
	for range 5 {
		file, err := os.Open(link)
		if err != nil {
			continue
		}
		info, err := file.Stat()
		_ = file.Close()
		if err == nil && os.SameFile(info, h.info) {
			return true
		}
	}
	return false
}

// nameBuffer 内核把名字写在这里。放在全局：地址是当成整数交出去的，不能在栈上
var nameBuffer struct {
	sync.Mutex
	name [unix.PathMax]byte
}

// kernelName 打开着的这个文件叫什么：大小写照盘上的，数据卷上的写成平时看到的样子（/Users，不是 /System/Volumes/Data/Users）
func kernelName(file *os.File) (string, error) {
	nameBuffer.Lock()
	defer nameBuffer.Unlock()
	if _, err := unix.FcntlInt(file.Fd(), unix.F_GETPATH, int(uintptr(unsafe.Pointer(&nameBuffer.name)))); err != nil {
		return "", &os.PathError{Op: "F_GETPATH", Path: file.Name(), Err: err}
	}
	return unix.ByteSliceToString(nameBuffer.name[:]), nil
}

// realName 真名，与 kernelName 说的一样：软链接解析掉，大小写照盘上的。打不开的（隐私保护不让看的目录）只解析软链接
func realName(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(real); err != nil || !info.IsDir() && !info.Mode().IsRegular() {
		return real, err
	}
	file, err := openReal(real, unix.O_EVTONLY)
	if err != nil {
		return real, nil
	}
	defer file.Close()
	if name, err := kernelName(file); err == nil {
		return name, nil
	}
	return real, nil
}

// realDir 还没有这个目录时，已经有的那几层先解析好：/var、/tmp、/etc 在 Mac 上都是软链接，照写的记下来的话，以后有了也对不上
func realDir(dir string) string {
	if real, err := realName(dir); err == nil {
		return real
	}
	if parent := filepath.Dir(dir); parent != dir {
		return filepath.Join(realDir(parent), filepath.Base(dir))
	}
	return dir
}
