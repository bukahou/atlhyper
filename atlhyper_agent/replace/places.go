package replace

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"AtlHyper/atlhyper_agent/machineconfig"
)

// Places 东西放在哪
type Places struct {
	Programs string // 程序；只有 root 写得了
	State    string // 平时跑着的那个服务存东西的目录，下载好的放在这里
	Runtime  string // 那个服务说自己现在怎样的目录。Linux 上跑着时才有，停了就没有了；Mac 上一直在
}

// 安装脚本放的地方（atlhyper_master_v2/machines 的 install.sh、install-mac.sh，两边由测试核对）
var (
	Installed      = Places{Programs: "/opt/atlhyper-machine", State: machineconfig.StateDir, Runtime: "/run/atlhyper-machine"}
	InstalledOnMac = Places{Programs: "/opt/atlhyper-machine", State: "/var/db/atlhyper-machine", Runtime: "/var/db/atlhyper-machine-run"}
)

// AgentUnit 平时跑着的那个服务
const AgentUnit = "atlhyper-machine-agent.service"

// 没有特权的那一边写的

// DownloadedProgram、DownloadedRelease 下载好的程序（解压过的）与它的发布说明
func (p Places) DownloadedProgram() string { return filepath.Join(p.State, "update-program") }
func (p Places) DownloadedRelease() string { return filepath.Join(p.State, "update-release") }

// Request 有这个文件，systemd（Mac 上是 launchd）就起这一段；里面写什么都不看
func (p Places) Request() string { return filepath.Join(p.Runtime, "update-request") }

// Healthy 新的说自己成了：连得上主控，机器自己的指标送到了。里面是它的版本
func (p Places) Healthy() string { return filepath.Join(p.Runtime, "healthy") }

// root 写的，那一边只读

// Program 现在用着的程序
func (p Places) Program() string  { return filepath.Join(p.Programs, "bin", "atlhyper-agent") }
func (p Places) next() string     { return p.Program() + ".next" }     // 拷进来、还没有换上的
func (p Places) previous() string { return p.Program() + ".previous" } // 换之前的那一份，成了才删

// Trying 正在换：有这个文件，机器起来时也起这一段
func (p Places) Trying() string { return filepath.Join(p.Programs, "trying") }

// Outcome 上一次怎样了
func (p Places) Outcome() string { return filepath.Join(p.Programs, "outcome") }

// scriptNote 安装脚本记着装的是哪一份：换过之后就不对了
func (p Places) scriptNote() string { return filepath.Join(p.Programs, "versions") }

var errNotAFile = errors.New("不是一个普通文件")

// openPlain 打开没有特权的那一边写的文件：软链接不跟，管道、设备不要，也不会卡在打开上。上一层目录都是 root 的，换不掉
func openPlain(file string) (*os.File, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errNotAFile
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// readPlain 最多读 most 个字节，更大的不要
func readPlain(file string, most int64) ([]byte, error) {
	f, err := openPlain(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, most+1))
	if err == nil && int64(len(content)) > most {
		err = errNotAFile
	}
	return content, err
}

// putFile 整个写好再换上，断电也不会只有一半
func putFile(file string, content []byte) error {
	f, err := os.OpenFile(file+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err := errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return err
	}
	return move(file+".new", file)
}

// move 改名，并等它真的记在盘上
func move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return syncDir(filepath.Dir(to))
}

// drop 删掉，没有也不算错；等它真的记在盘上
func drop(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDir(filepath.Dir(file))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
