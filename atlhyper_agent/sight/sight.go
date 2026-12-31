package sight

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"syscall"

	"AtlHyper/common/logger"
)

var log = logger.Module("Sight")

// handedOn 关好之后换成自己重新跑一次，给了哪些由这个环境变量带过去
const handedOn = "ATLHYPER_SIGHT"

// View 关好之后的样子；零值 = 没有关
type View struct {
	Closed bool
	given  map[string]string // 给了的各在哪 → 那时是哪一个；那时还没有的为空
}

// Narrow 把自己关进只看得到 list 的样子里。成了会换成自己重新跑一次（同一个进程号、同样的参数与环境），所以要在做别的事之前叫；
// 重新跑的那一次叫到这里时才返回。没有这一层的、没有成的当场返回，照旧跑
func Narrow(list []Place) View {
	if text, again := os.LookupEnv(handedOn); again {
		_ = os.Unsetenv(handedOn)
		v := View{Closed: true}
		if err := errors.Join(json.Unmarshal([]byte(text), &v.given), provenClosed()); err != nil {
			log.Warn("只看得到该看的目录：没有关上，照旧跑", "err", err)
			return View{}
		}
		log.Info("只看得到该看的目录，别处的文件读不到", "places", len(v.given))
		return v
	}
	given := map[string]string{}
	for _, p := range list {
		given[p.Path] = idOf(p.Path)
	}
	text, err := json.Marshal(given)
	if err == nil {
		err = closeAndRunAgain(list, handedOn+"="+string(text))
	}
	log.Info("这台机器上没有「只看得到该看的目录」这一层，照旧跑：读得到什么只看文件自己的权限", "why", err)
	return View{}
}

// notGiven 哪里都有、谁都读得了、我们用不到的一个，从来不给
const notGiven = "/dev/zero"

var errStillOpen = fmt.Errorf("没有给的 %s 还打得开", notGiven)

// provenClosed 真的关上了没有：打开一个没有给的试试
func provenClosed() error {
	f, err := os.Open(notGiven)
	if err != nil {
		return nil
	}
	return errors.Join(errStillOpen, f.Close())
}

// Stale 关好之后才有的、换成了另一个的，现在看不到：返回头一个，重新起来一次就看得到。list 是照现在的样子再列一遍的。
// 先看是不是换了：文件自己的权限不让读的，重新起来也读不到
func (v View) Stale(list []Place) string {
	if !v.Closed {
		return ""
	}
	at := slices.IndexFunc(list, func(p Place) bool {
		if now := idOf(p.Path); p.Once || now == "" || now == v.given[p.Path] {
			return false
		}
		f, err := os.OpenFile(p.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err == nil { // 换了，但在别的给了的目录里
			_ = f.Close()
		}
		return errors.Is(err, fs.ErrPermission)
	})
	if at < 0 {
		return ""
	}
	return list[at].Path
}

// CanRead 现在读不读得到：文件打开，目录看一眼里面。给 can-read 用
func CanRead(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.IsDir() {
		return err
	}
	_, err = f.Readdirnames(-1)
	return err
}

// idOf 现在是哪一个；没有的、看不了的为空
func idOf(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}
