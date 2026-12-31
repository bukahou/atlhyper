// agentrelease 给外面的机器用的程序（atlhyper-agent）写发布说明、签名，与生成签名用的钥匙。
//
//	go run ./tools/agentrelease new-key 2027 ~/agent-signing-key
//	    生成一把。私钥写进第二个参数那个文件（只有自己读得了，⛔ 不能在仓里），公钥加进 common/agentrelease/keys.txt
//	go run ./tools/agentrelease describe -version … -built … -os linux -arch amd64 [-key-file …] <程序>
//	    写出发布说明；给了私钥的签上名。镜像构建时用（deploy/docker/Dockerfile.controller）
//	go run ./tools/agentrelease script -version … -built … -templates atlhyper_master_v2/machines [-key-file …] <放着几种程序的目录>
//	    拼出主控会给机器的那一份安装脚本，写出它的说明；给了私钥的签上名。镜像构建时用，程序都放好之后
//
// 第一次用：
//
//  1. new-key，把 keys.txt 的改动提交、推上去
//  2. 私钥放进仓库的 Actions secret：gh secret set AGENT_SIGNING_KEY < ~/agent-signing-key
//  3. 私钥另存一份到只有自己看得到的地方，删掉本机这个文件
//
// 从这之后发布的一版起，装着它的机器就能从网页更新。没有这枚 secret 时一切照常，只是不能从网页更新。
//
// 换一把新的：再跑一次 new-key，keys.txt 里就有两把，两把签的都认。先用旧的那把发布一版，等各台机器都换上，
// 再把 secret 换成新的，之后发布的删掉旧的那一行。
//
// 私钥丢了：照第一次用的重来一遍。已经装着的机器不认得新的那把，各自再跑一次页面上的命令就好。
// 私钥让别人拿到了：当场换掉 secret，keys.txt 里删掉那一行、加上新的，发布一版，各台机器都再跑一次命令。
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"AtlHyper/common/agentrelease"
)

// keysFile 公钥放在哪，相对仓的根目录
const keysFile = "common/agentrelease/keys.txt"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "agentrelease:", err)
		os.Exit(1)
	}
}

func run(args []string, out, notes io.Writer) error {
	if len(args) == 0 {
		return errors.New("要写 new-key、describe 或 script，用法见 tools/agentrelease/main.go 开头")
	}
	switch args[0] {
	case "new-key":
		if len(args) != 3 {
			return errors.New("用法：new-key <名字> <私钥写到哪个文件>")
		}
		return newKey(keysFile, args[1], args[2], notes)
	case "describe":
		return describe(args[1:], agentrelease.TrustedKeys(), time.Now(), out, notes)
	case "script":
		return describeScript(args[1:], agentrelease.TrustedKeys(), time.Now(), out, notes)
	}
	return fmt.Errorf("不认识 %q：只有 new-key、describe 与 script", args[0])
}

func newKey(keysFile, name, privateFile string, notes io.Writer) error {
	if len(strings.Fields(name)) != 1 || strings.HasPrefix(name, "#") {
		return errors.New("名字里不能有空格，不能以 # 开头")
	}
	known, err := os.ReadFile(keysFile)
	if err != nil {
		return fmt.Errorf("要在仓的根目录下跑：%w", err)
	}
	if err := outsideRepository(privateFile); err != nil {
		return err
	}
	private, public, err := agentrelease.NewKey()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(privateFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // 已经有的不盖掉：可能是正在用的那一把
	if err != nil {
		return err
	}
	_, err = f.WriteString(private + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.WriteFile(keysFile, []byte(strings.TrimRight(string(known), "\n")+"\n"+name+" "+public+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(notes, "私钥在 %s：放进 Actions secret AGENT_SIGNING_KEY，另存一份，再删掉这个文件\n公钥加进了 %s：提交、推上去\n", privateFile, keysFile)
	return nil
}

// outsideRepository 私钥不能写在一个 git 仓里
func outsideRepository(file string) error {
	dir, err := filepath.Abs(filepath.Dir(file))
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		return err
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return fmt.Errorf("%s 是一个 git 仓，私钥不能放在里面", dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

func describe(args []string, trusted agentrelease.Keys, now time.Time, out, notes io.Writer) error {
	flags := flag.NewFlagSet("describe", flag.ContinueOnError)
	flags.SetOutput(notes)
	var r agentrelease.Release
	flags.StringVar(&r.Version, "version", "", "哪一版")
	flags.StringVar(&r.OS, "os", "linux", "给哪种系统")
	flags.StringVar(&r.Arch, "arch", "", "给哪种架构")
	built := flags.Int64("built", 0, "这一版的时刻（秒数），与编进程序的相同；没有时不写说明")
	keyFile := flags.String("key-file", "", "私钥在哪个文件；没有这个文件、文件是空的，就不签名")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("要写正好一个程序")
	}
	var err error
	if r.Built, err = plausible(*built, now); err != nil {
		return err
	}
	program, err := os.Open(flags.Arg(0))
	if err != nil {
		return err
	}
	defer program.Close()
	sum := sha256.New()
	if r.Size, err = io.Copy(sum, program); err != nil {
		return err
	}
	r.SHA256 = hex.EncodeToString(sum.Sum(nil))
	private, err := signer(*keyFile, trusted, notes)
	if err != nil {
		return err
	}
	if private != nil {
		if r, err = r.SignedWith(private); err != nil {
			return err
		}
	}
	if _, err := agentrelease.Parse(r.Encode()); err != nil {
		return fmt.Errorf("版本 %q、架构 %q：%w", r.Version, r.Arch, err)
	}
	_, err = out.Write(r.Encode())
	return err
}

// plausible 这一版的时刻说得过去
func plausible(built int64, now time.Time) (time.Time, error) {
	if built <= 0 {
		return time.Time{}, errors.New("没有写 -built：说不出这一版是什么时候的")
	}
	at := time.Unix(built, 0)
	if at.After(now.Add(24 * time.Hour)) {
		return time.Time{}, fmt.Errorf("这一版的时刻是 %s，还没有到：装上它的机器在那之前换不了更新的", at.UTC().Format(time.RFC3339))
	}
	return at, nil
}

// signer 用哪把私钥签；不签时为空，并说一句
func signer(keyFile string, trusted agentrelease.Keys, notes io.Writer) (ed25519.PrivateKey, error) {
	private, err := readKey(keyFile)
	switch {
	case err != nil:
		return nil, err
	case private == nil:
		fmt.Fprintln(notes, "没有签名用的私钥：这一版没有签名，不能从网页更新")
		return nil, nil
	case !trusted.Has(private):
		fmt.Fprintln(notes, "这把私钥的公钥不在 "+keysFile+" 里，签了也没有机器认：这一版没有签名，不能从网页更新")
		return nil, nil
	}
	return private, nil
}

func readKey(file string) (ed25519.PrivateKey, error) {
	if file == "" {
		return nil, nil
	}
	content, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) || err == nil && strings.TrimSpace(string(content)) == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return agentrelease.ParsePrivateKey(string(content))
}
