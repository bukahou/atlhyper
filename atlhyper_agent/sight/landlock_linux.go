package sight

import (
	"debug/elf"
	"fmt"
	"os"
	"runtime"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// 各种用法要的权限。都按最新的内核写，用的时候去掉这台不认得的
const (
	rightsList  = unix.LANDLOCK_ACCESS_FS_READ_DIR
	rightsRead  = unix.LANDLOCK_ACCESS_FS_READ_FILE | rightsList
	rightsRun   = unix.LANDLOCK_ACCESS_FS_EXECUTE | rightsRead
	rightsWrite = rightsRead | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_REFER | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_MAKE_SYM
	// rightsOfFile 给单个文件的只能是这几样，多写了内核不收
	rightsOfFile = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
)

var rightsOf = map[Access]uint64{Read: rightsRead, List: rightsList, Run: rightsRun, Write: rightsWrite}

// handledBy 这一版的内核管得了哪些：第一版的十三样，之后一版多几样。写在里面、没有给的就是不许
func handledBy(abi int) unix.LandlockRulesetAttr {
	attr := unix.LandlockRulesetAttr{Handled_access_fs: unix.LANDLOCK_ACCESS_FS_MAKE_SYM<<1 - 1}
	if abi >= 2 { // 在两个目录之间改名。更早的一律不许
		attr.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		attr.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if abi >= 5 {
		attr.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	if abi >= 6 { // 不给外面的进程发信号，不连它们的抽象套接字：节点上有与我们同一个账号的进程
		attr.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}
	return attr
}

// newestABI 最多用到第几版；测试时调低，看老内核上怎样
var newestABI = 8

// closeAndRunAgain 关好，换成自己重新跑一次；成了就不回来。
//
// 只管得了叫它的那一个线程，而 Go 的程序有好几个。所以在一个线程上关好，由它换成自己重新跑：换了之后只剩这一个线程，新起的都跟着它。
// ⛔ 这个线程不放回去：没有成时它可能已经关上了，随着这个协程一起没有，别的线程照旧
func closeAndRunAgain(list []Place, note string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	list = append(slices.Clone(list), Place{Path: program, Access: Run})
	if needsLibraries(program) { // 发布的是静态编的；测试、本地用 cgo 编的不是
		list = append(list, libraries()...)
	}
	failed := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		err := closeThread(list)
		if err == nil {
			err = syscall.Exec(program, os.Args, append(os.Environ(), note))
		}
		failed <- err
	}()
	return <-failed
}

func needsLibraries(program string) bool {
	file, err := elf.Open(program)
	if err != nil {
		return false
	}
	defer file.Close()
	return slices.ContainsFunc(file.Progs, func(p *elf.Prog) bool { return p.Type == elf.PT_INTERP })
}

func closeThread(list []Place) error {
	version, _, code := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if code != 0 { // 内核没有：ENOSYS；开机时没有打开：EOPNOTSUPP；容器的 seccomp 不让用：EPERM
		return fmt.Errorf("内核的 Landlock 用不了：%w", code)
	}
	attr := handledBy(min(int(version), newestABI))
	ruleset, _, code := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if code != 0 {
		return fmt.Errorf("建 Landlock 的规则：%w", code)
	}
	defer unix.Close(int(ruleset))
	for _, p := range list {
		if err := allow(int(ruleset), p, attr.Handled_access_fs); err != nil {
			return fmt.Errorf("准许 %s：%w", p.Path, err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("不再要新的特权：%w", err)
	}
	if _, _, code := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); code != 0 {
		return fmt.Errorf("照 Landlock 的规则关上：%w", code)
	}
	return nil
}

// allow 准许一个地方；还没有的、走不到的跳过，本来就读不到
func allow(ruleset int, p Place, handled uint64) error {
	fd, err := unix.Open(p.Path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	rights := rightsOf[p.Access] & handled
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		rights &= rightsOfFile
	}
	if rights == 0 { // 只列名字的给了一个文件：没有可给的
		return nil
	}
	rule := unix.LandlockPathBeneathAttr{Allowed_access: rights, Parent_fd: int32(fd)}
	if _, _, code := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); code != 0 {
		return code
	}
	return nil
}
