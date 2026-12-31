package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/common/agentrelease"
	"AtlHyper/model_v3/machine"
)

// macPlatform Mac 用的程序有自己的版本，写在它的发布说明里
var macPlatform = machine.PlatformOf(machine.SystemMac, "arm64")

// describeScript 主控起来以后照同样的几份、同样的几个程序再拼一次，与这里签的比：拼得不一样的它不给说明，机器就当没有签过
func describeScript(args []string, trusted agentrelease.Keys, now time.Time, out, notes io.Writer) error {
	flags := flag.NewFlagSet("script", flag.ContinueOnError)
	flags.SetOutput(notes)
	version := flags.String("version", "", "哪一版：主控的镜像标签")
	built := flags.Int64("built", 0, "这一版的时刻（秒数）")
	templates := flags.String("templates", "", "install.sh、install-mac.sh、atlhyper-run.sh 在哪个目录")
	keyFile := flags.String("key-file", "", "私钥在哪个文件；没有这个文件、文件是空的，就不签名")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("要写放着几种程序的那个目录")
	}
	at, err := plausible(*built, now)
	if err != nil {
		return err
	}
	script, err := composeScript(*version, *templates, flags.Arg(0))
	if err != nil {
		return err
	}
	about := agentrelease.DescribeScript(*version, at, script)
	private, err := signer(*keyFile, trusted, notes)
	if err != nil {
		return err
	}
	if private != nil {
		if about, err = about.SignedWith(private); err != nil {
			return err
		}
	}
	if _, err := agentrelease.ParseScript(about.Encode()); err != nil {
		return fmt.Errorf("版本 %q：%w", *version, err)
	}
	_, err = out.Write(about.Encode())
	return err
}

func composeScript(version, templates, programs string) ([]byte, error) {
	var parts agentrelease.ScriptParts
	for name, part := range map[string]*[]byte{"install.sh": &parts.Main, "install-mac.sh": &parts.Mac, "atlhyper-run.sh": &parts.RunCommand} {
		content, err := os.ReadFile(filepath.Join(templates, name))
		if err != nil {
			return nil, err
		}
		*part = content
	}
	var failed error
	carried := map[string]string{}
	script := parts.Compose(version, "", func(platform string) string {
		sum, err := sumOf(filepath.Join(programs, "atlhyper-agent-"+platform+".gz"))
		if err != nil {
			failed = errors.Join(failed, err)
		}
		if sum != "" {
			carried[platform] = sum
		}
		return sum
	})
	if failed != nil {
		return nil, failed
	}
	if len(carried) == 0 {
		return nil, fmt.Errorf("%s 里一个程序都没有", programs)
	}
	if carried[macPlatform.String()] == "" {
		return script, nil
	}
	content, err := os.ReadFile(filepath.Join(programs, macPlatform.ReleaseFile()))
	if err != nil {
		return nil, err
	}
	mac, err := agentrelease.Parse(content)
	if err != nil {
		return nil, err
	}
	return parts.Compose(version, mac.Version, func(platform string) string { return carried[platform] }), nil
}

// sumOf 没有带着这一种的为空
func sumOf(file string) (string, error) {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
