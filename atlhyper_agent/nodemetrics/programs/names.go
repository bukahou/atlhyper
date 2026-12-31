package programs

import (
	"bytes"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"AtlHyper/model_v3/metrics"
)

// commLength 内核记的程序名最多这么长，更长的截断
const commLength = 15

var (
	// leadingWord 程序名开头那一段：有的程序把自己的名字改成一句话（npm run build --…），后面的是参数
	leadingWord = regexp.MustCompile(`^[(]?([A-Za-z0-9_][A-Za-z0-9_.+@-]*)`)
	interpreter = regexp.MustCompile(`^(python|node|nodejs|bun|deno|ruby|perl|php|lua|luajit|Rscript|bash|sh|dash|zsh|ksh|fish|java)[0-9.]*$`)
	scriptFile  = regexp.MustCompile(`[.](py|pyz|js|mjs|cjs|ts|mts|rb|pl|php|phar|lua|R|r|sh|bash|zsh|ksh|fish|jar)$`)
	moduleName  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*([.][A-Za-z_][A-Za-z0-9_]*)*$`)
)

// renamedThreads 主线程改过名字、看不出是什么程序的
var renamedThreads = []string{"MainThread", "node-MainThread"}

// inlineCode 后面跟着的是代码，不是文件：没有脚本。几个字母可以写在一起（bash -lc、perl -ne）
var inlineCode = regexp.MustCompile(`^(-[A-Za-z0-9]*[ceE]|-p|-s|-|--eval|--print)$`)

// takesValue 后面那个词是它的值
var takesValue = []string{"-r", "--require", "--import", "--loader", "--experimental-loader", "--env-file", "--rcfile", "--init-file",
	"-o", "+o", "-O", "+O", "-X", "-W", "-I", "-cp", "-classpath", "--class-path", "-p"}

// nameOf 一个进程叫什么。comm 是内核记的程序名；arguments 只在它不够时才读
func nameOf(comm string, arguments func() []string) string {
	found := leadingWord.FindStringSubmatch(comm)
	if found == nil {
		return ""
	}
	name := found[1]
	switch {
	case slices.Contains(renamedThreads, comm):
		args := arguments()
		if len(args) == 0 || !metrics.ValidProgramName(filepath.Base(args[0])) {
			return name
		}
		name = filepath.Base(args[0])
		if interpreter.MatchString(name) {
			return orElse(scriptName(name, args[1:]), name)
		}
	case interpreter.MatchString(name):
		if args := arguments(); len(args) > 1 {
			return orElse(scriptName(name, args[1:]), name)
		}
	case len(comm) == commLength && name == comm: // 截断了的：完整的名字在第一个，脚本自己带着 #! 的在第二个
		for i, arg := range arguments() {
			if base := filepath.Base(arg); i < 2 && strings.HasPrefix(base, comm) && metrics.ValidProgramName(base) {
				return base
			}
		}
	}
	return name
}

func orElse(name, otherwise string) string {
	if name == "" {
		return otherwise
	}
	return name
}

// scriptName 解释器在跑哪个脚本；认不准时为空。只看第一个不是选项的词，⛔ 再往后是脚本自己的参数，不看。
//
// 紧跟着解释器的一定是脚本。前面有过选项的，分不清它是选项的值还是脚本：只收后缀看得出是脚本的
func scriptName(program string, args []string) string {
	subcommands := strings.HasPrefix(program, "bun") || strings.HasPrefix(program, "deno") // 「deno run x.ts」
	needsSuffix := subcommands || program == "java"
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--", subcommands && arg == "run":
		case arg == "-m" && strings.HasPrefix(program, "python"):
			if i+1 < len(args) && moduleName.MatchString(args[i+1]) {
				return args[i+1]
			}
			return ""
		case inlineCode.MatchString(arg):
			return ""
		case slices.Contains(takesValue, arg):
			needsSuffix = true
			i++
		case strings.HasPrefix(arg, "-"):
			needsSuffix = true
		default:
			base := filepath.Base(arg)
			if !strings.ContainsAny(arg, " \t\n=:") && metrics.ValidProgramName(base) && (!needsSuffix || scriptFile.MatchString(base)) {
				return base
			}
			return ""
		}
	}
	return ""
}

// splitArguments /proc/<pid>/cmdline 里各个参数之间是一个 0
func splitArguments(raw []byte) []string {
	raw = bytes.TrimRight(raw, "\x00")
	if len(raw) == 0 {
		return nil
	}
	return strings.Split(string(raw), "\x00")
}
