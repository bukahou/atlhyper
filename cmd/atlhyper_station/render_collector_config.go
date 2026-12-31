package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"AtlHyper/common/secretdir"
	"AtlHyper/model_v3/middleware"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
)

// onlyRole --role 唯一认的值。以前每台机器上的那一个也由这里生成，用它分开；现在不用写，写了的清单照样跑
const onlyRole = "station"

// renderCollectorConfig 子命令 render-collector-config：配置写成文件，给单独的官方采集器用。现在的安装包用 collect，用这个的是还没有换过的清单。返回退出码，意思同 run
func renderCollectorConfig(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("render-collector-config", flag.ContinueOnError)
	flags.SetOutput(stderr)
	role := flags.String("role", onlyRole, "不用写，只有 "+onlyRole+" 这一个")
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

	if *role != onlyRole {
		fmt.Fprintf(stderr, "不认识的 --role %q：只有 %s。每台机器上的那一个采集器是单独的程序 atlhyper-agent，自己生成自己的配置\n", *role, onlyRole)
		return 2
	}
	params, err := config.LoadCollectorParams()
	if err != nil {
		fmt.Fprintf(stderr, "生成采集器的配置要的环境变量不对：\n%v\n", err)
		return 1
	}
	params.Accounts = copyMiddlewareAccounts(stderr)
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

func readMiddlewareAccounts(dir string, stderr io.Writer) []middleware.Account {
	values, _, err := secretdir.Read(dir)
	if err != nil {
		fmt.Fprintf(stderr, "中间件的账号没有读全：%v\n", err)
	}
	accounts, _ := middleware.ParseAccounts(values)
	return accounts
}

// copyMiddlewareAccounts 把用户放在 Secret 里的只读账号抄给采集器。抄不成只是那几套没有数，⛔ 不拦着别的数据。
// ⛔ 只说有几份、哪里不对，不打印内容
func copyMiddlewareAccounts(stderr io.Writer) (out collectorconfig.MiddlewareAccounts) {
	from, to := config.MiddlewareAccountDirs()
	accounts := readMiddlewareAccounts(from, stderr)
	if len(accounts) == 0 {
		return out
	}
	if to == "" {
		fmt.Fprintln(stderr, "中间件的账号没有地方抄给采集器：STATION_COLLECTOR_SECRETS_DIR 没有配")
		return out
	}
	for name, content := range collectorconfig.AccountFiles(accounts) {
		if err := replaceFile(filepath.Join(to, name), []byte(content)); err != nil {
			fmt.Fprintf(stderr, "中间件的账号没有抄成，这几套收不到：%v\n", err)
			return out
		}
	}
	return collectorconfig.MiddlewareAccounts{Dir: to, List: accounts}
}
