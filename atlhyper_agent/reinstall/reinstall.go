// Package reinstall 装过的机器上再跑一次安装脚本：多准许读一个文件、换成新的一版时用（machine.RerunCommand）。
//
// 脚本来自主控，用 root 跑。这里先拿它的说明，签名、种类、时刻都对，再拿脚本核对大小与校验和，全对得上才跑；
// 脚本里写着程序的校验和，它下载的程序也就跟着核对了。主控给什么都换不成别的：最多是不跑。
// 第一次装的时候机器上还没有这个程序，没有东西可以核对，照旧是下载脚本直接跑。
package reinstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

const (
	// connectionFile 安装脚本写下的地址与令牌，Linux 与 Mac 放在同一个地方
	connectionFile = "/etc/atlhyper-machine/connection.env"
	// askWithin 向主控要一样东西最多等多久
	askWithin = time.Minute
	// givenName 脚本说到自己时叫什么：与页面上下载它、拿掉时写的一样。有了这个，脚本就不会去主控换一份最新的来跑
	givenName = "ATLHYPER_SCRIPT=atlhyper-machine.sh"
)

type rerun struct {
	programs   string // 程序放在哪，只有 root 写得了
	connection string
	keys       agentrelease.Keys
	built      time.Time // 装着的这一版的时刻；说不出时为零值
	root       bool
	stdin      io.Reader
	stdout     io.Writer
	stderr     io.Writer
}

// Knows 装着的这个程序认得哪几把钥匙签的脚本；说不出自己是什么时候的（本地编的）核对不了，为空
func Knows() []string {
	if buildinfo.Built().IsZero() {
		return nil
	}
	return agentrelease.TrustedKeys().IDs()
}

// Run 拿脚本、核对、跑；args 只认 --remote-updates 与 --no-remote-updates。返回脚本的退出码；err 不为空就是没有跑
func Run(ctx context.Context, args []string) (code int, err error) {
	r := &rerun{programs: replace.Installed.Programs, connection: connectionFile, keys: agentrelease.TrustedKeys(), built: buildinfo.Built(), root: os.Geteuid() == 0,
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}
	return r.run(ctx, args)
}

func (r *rerun) run(ctx context.Context, args []string) (int, error) {
	if len(args) > 1 || len(args) == 1 && !slices.Contains([]string{"--remote-updates", "--no-remote-updates"}, args[0]) {
		return 0, fmt.Errorf("the only options are --remote-updates and --no-remote-updates, not %q", args)
	}
	if !r.root {
		return 0, errors.New("root is needed: run it with sudo")
	}
	if r.built.IsZero() {
		return 0, errors.New("the program on this machine was built locally and cannot tell what is newer")
	}
	master, err := r.master()
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(r.stdout, "Asking %s for its installation script ...\n", master)
	about, err := r.describe(ctx, master)
	if err != nil {
		return 0, err
	}
	script, err := ask(ctx, master, machine.InstallScriptFile, about.Size)
	if err != nil {
		return 0, err
	}
	if !about.Describes(script) {
		return 0, fmt.Errorf("the script that %s gives is not the one that was signed", master)
	}
	fmt.Fprintf(r.stdout, "It is signed by the AtlHyper project, version %s. Running it.\n", about.Version)
	return r.execute(ctx, script, args)
}

// master 装的时候写下的地址
func (r *rerun) master() (string, error) {
	content, err := os.ReadFile(r.connection)
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("nothing of it is installed on this machine: copy the command from the web UI, under Settings, Clusters, Add a machine")
	}
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(content)) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "ATLHYPER_TO="); ok {
			address, err := url.Parse(value)
			if err != nil || address.Scheme != "http" && address.Scheme != "https" || address.Host == "" {
				return "", fmt.Errorf("the address in %s is not one", r.connection)
			}
			return strings.TrimRight(value, "/"), nil
		}
	}
	return "", fmt.Errorf("there is no address in %s", r.connection)
}

// describe 脚本的说明；返回的都核对过：信得过的钥匙签的、说的是安装脚本、不比装着的程序旧。
// 与装着的同一版也行：多点名一个文件时，多半就是同一版
func (r *rerun) describe(ctx context.Context, master string) (agentrelease.Script, error) {
	content, err := ask(ctx, master, machine.InstallScriptRelease, agentrelease.MaxEncoded)
	if errors.Is(err, errNotThere) {
		return agentrelease.Script{}, fmt.Errorf("%s does not have a signed script: it was built without the key of the AtlHyper project, or is older than this. "+
			"The command in the web UI then downloads the script and runs it unchecked, which trusts %[1]s completely", master)
	}
	if err != nil {
		return agentrelease.Script{}, err
	}
	about, err := agentrelease.ParseScript(content)
	if err != nil {
		return agentrelease.Script{}, fmt.Errorf("what %s says about its script cannot be understood", master)
	}
	switch err := r.keys.Verify(about); {
	case errors.Is(err, agentrelease.ErrUnsigned):
		return agentrelease.Script{}, fmt.Errorf("the script of %s has no signature", master)
	case err != nil:
		return agentrelease.Script{}, fmt.Errorf("the script of %s is not signed by the AtlHyper project", master)
	case about.Built.Before(r.built):
		return agentrelease.Script{}, fmt.Errorf("the script of %s is older than the program on this machine (%s, before %s)", master, about.Built.Format(time.RFC3339), r.built.UTC().Format(time.RFC3339))
	}
	return about, nil
}

var errNotThere = errors.New("404")

// ask 向主控要一样东西，最多 most 个字节。不带令牌：谁都取得到
func ask(ctx context.Context, master, file string, most int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, master+machine.ProgramsPath+file, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be reached: %w", master, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, fmt.Errorf("%s has no %s: %w", master, file, errNotThere)
	default:
		return nil, fmt.Errorf("%s answered %s when asked for %s", master, resp.Status, file)
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return nil, fmt.Errorf("getting %s from %s failed: %w", file, master, err)
	}
	return content, nil // 多出来的留给核对的说：对不上
}

// execute 核对过的那几个字节写进只有 root 进得去的新目录再跑，核对过之后别的用户换不掉。
// 目录在放程序的地方里面，与程序一样只有 root 写得了；Mac 上从上一层继承来的访问控制列表，安装时在那里已经去掉了，放在别处会带上。
// 脚本换程序时会连它一起删掉，正在跑的不受影响
func (r *rerun) execute(ctx context.Context, script []byte, args []string) (int, error) {
	dir, err := os.MkdirTemp(r.programs, "script-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, machine.InstallScriptFile)
	if err := os.WriteFile(file, script, 0o600); err != nil {
		return 0, err
	}
	command := exec.CommandContext(ctx, "/bin/sh", append([]string{file, "--update"}, args...)...)
	command.Env = append(os.Environ(), givenName) // 同一个名字写了两次时，后面的算数
	command.Stdin, command.Stdout, command.Stderr = r.stdin, r.stdout, r.stderr
	command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) } // 它自己收拾完再退出
	err = command.Run()
	if command.ProcessState == nil {
		return 0, err
	}
	if code := command.ProcessState.ExitCode(); code >= 0 {
		return code, nil
	}
	return 1, nil // 让信号停掉的
}
