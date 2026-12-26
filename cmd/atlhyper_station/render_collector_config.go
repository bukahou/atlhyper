package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
)

// renderCollectorConfig 子命令 render-collector-config：返回退出码，意思同 run
func renderCollectorConfig(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("render-collector-config", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("output", "", "写到哪个文件（目录要已经有）")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "多出来的参数：%q\n", flags.Args())
		return 2
	}
	if *output == "" {
		fmt.Fprintln(stderr, "没有说写到哪：要带 --output <路径>")
		return 2
	}

	params, err := config.LoadCollectorParams()
	if err != nil {
		fmt.Fprintf(stderr, "生成采集器的配置要的环境变量不对：\n%v\n", err)
		return 1
	}
	content, err := collectorconfig.Render(params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := replaceFile(*output, content); err != nil {
		fmt.Fprintf(stderr, "写采集器的配置：%v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "采集器的配置写好了：%s（%d 字节）\n", *output, len(content))
	return 0
}

// replaceFile 先写在旁边再改名：中途失败时原来的文件不动，采集器也读不到写了一半的
func replaceFile(path string, content []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // 改名成功之后已经没有这个文件，删不到是正常的
	_, writeErr := temp.Write(content)
	modeErr := temp.Chmod(0o644) // 采集器用自己的账号读它
	if err := errors.Join(writeErr, modeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
