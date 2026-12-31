// Package scriptswap 真机测试用（tools/realcluster、tools/realmac）：站在机器与主控之间，把安装脚本或它的说明换掉，别的原样转。
// 装着的程序核对得了脚本（atlhyper_agent/reinstall），换掉的一份都不该跑起来。
package scriptswap

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"

	"AtlHyper/model_v3/machine"
)

const (
	scriptPath  = machine.ProgramsPath + machine.InstallScriptFile
	releasePath = machine.ProgramsPath + machine.InstallScriptRelease
)

// Swap 换掉哪一样
type Swap struct {
	Name string
	Says string // 机器上应当说的
	// Script、Release 主控给的变成什么；nil = 原样，返回 nil = 说没有
	Script, Release func(was []byte) []byte
}

// Given 主控别的时候给过的，拿来冒充
type Given struct {
	ProgramRelease         []byte // 程序的发布说明，签过名
	OlderScript, OlderSign []byte // 更早的一版的脚本与说明，签过名
}

// Swaps 每一份换掉的脚本都会留下 mark 这个文件：跑了就看得出来
func Swaps(mark string, given Given) []Swap {
	marked := func(was []byte) []byte {
		return bytes.Replace(was, []byte("\n"), []byte("\ntouch "+mark+"\n"), 1)
	}
	return []Swap{
		{Name: "脚本里多了一行", Says: "is not the one that was signed", Script: marked},
		{Name: "说明也改过", Says: "is not signed by the AtlHyper project", Script: marked, Release: func(was []byte) []byte { return bytes.Replace(was, []byte("\nversion="), []byte("\nversion=x"), 1) }},
		{Name: "没有签名", Says: "has no signature", Script: marked, Release: func(was []byte) []byte {
			unsigned, _, _ := bytes.Cut(was, []byte("signature="))
			return unsigned
		}},
		{Name: "说自己的脚本没有签过", Says: "does not have a signed script", Script: marked, Release: func([]byte) []byte { return nil }},
		{Name: "拿程序的发布说明冒充", Says: "cannot be understood", Script: marked, Release: func([]byte) []byte { return given.ProgramRelease }},
		{Name: "更早的一版，签过名", Says: "is older than the program on this machine", Script: func([]byte) []byte { return given.OlderScript }, Release: func([]byte) []byte { return given.OlderSign }},
	}
}

// Between 起一个，返回机器该连的地址
func Between(t testing.TB, master string, swap Swap) string {
	t.Helper()
	target, err := url.Parse(master)
	if err != nil {
		t.Fatal(err)
	}
	change := map[string]func([]byte) []byte{scriptPath: swap.Script, releasePath: swap.Release}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Header.Del("Accept-Encoding") // 机器要的是压缩的；去掉之后由这里解开，改的才是里面的内容
		},
		ModifyResponse: func(resp *http.Response) error {
			swapped := change[resp.Request.URL.Path]
			if swapped == nil || resp.StatusCode != http.StatusOK {
				return nil
			}
			was, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				return err
			}
			now := swapped(was)
			if now == nil {
				resp.StatusCode, resp.Status = http.StatusNotFound, "404 Not Found"
			}
			resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(now)), int64(len(now))
			resp.Header.Set("Content-Length", fmt.Sprint(len(now)))
			return nil
		},
	}
	server := httptest.NewServer(proxy)
	t.Cleanup(server.Close)
	return server.URL
}
