package collectorconfig

import (
	"strconv"
	"strings"
)

// 从一行日志里认级别。只认结构明确的几种写法，认不出就空着；⛔ 不在一句话里找 error 之类的词。
// 每一种都从行首认起：同样的字样出现在一句话中间时不算。
//
// 认的是写法，不是哪个程序：同一种写法有很多程序在用。

// logLevelKeys JSON 日志里放级别的字段，只看最外面一层，前面的先认
var logLevelKeys = []string{"level", "severity", "lvl", "log.level", "levelname"}

// logLevelPatterns 不是 JSON 的几种写法，级别是 level 那一组，前面的先认
var logLevelPatterns = []string{
	// [2026/12/26 11:16:11.951 +00:00] [WARN] …，两个方括号之间可以没有空格，级别后面可以补空格
	`^\[[^\[\]]*[0-9]{2}:[0-9]{2}:[0-9]{2}[^\[\]]*\] ?\[(?P<level>[A-Za-z]+) *\]`,
	// klog：W1226 11:16:11.951614   12345 reflector.go:561] …
	`^(?P<level>[IWEF])[0-9]{4} [0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]+ +[0-9]+ [^ ]+:[0-9]+\]`,
	// 键=值：time="2026-12-26T11:16:11Z" level=warning msg="…"。级别前面只能是别的 键=值
	`^(?:[A-Za-z0-9_.-]+=(?:"(?:[^"\\]|\\.)*"|[^" ]*) +)*?(?:level|lvl|severity)="?(?P<level>[A-Za-z]+)"?(?: |$)`,
}

// logLevel 一个级别：入库的写法（也是 OTLP 里那个级别数字的名字）、日志里会写成什么（大小写不论）
type logLevel struct {
	text  string
	names []string
}

// logLevels 各家的叫法对到 OTel 的哪一级，照 OTel 日志数据模型附录里的对照表
var logLevels = []logLevel{
	{"TRACE", []string{"t", "trace"}},
	{"DEBUG", []string{"d", "debug"}},
	{"INFO", []string{"i", "info", "information", "informational", "notice"}},
	{"WARN", []string{"w", "warn", "warning"}},
	{"ERROR", []string{"e", "err", "error", "severe", "crit", "alert", "dpanic", "panic"}},
	{"FATAL", []string{"f", "fatal", "critical", "emerg", "emergency"}},
}

// recognizeLogLevel 认级别的语句。cache 是每条日志自己的暂存，不会入库
func recognizeLogLevel() []string {
	const notYet = ` where cache["level"] == nil`
	statements := []string{`set(cache["json"], ParseJSON(body)) where IsMatch(body, ` + quoteOTTL(`^\{`) + `)`}
	for _, key := range logLevelKeys {
		statements = append(statements, `set(cache["level"], cache["json"][`+quoteOTTL(key)+`])`+notYet)
	}
	for _, pattern := range logLevelPatterns {
		statements = append(statements, `set(cache["level"], ExtractPatterns(body, `+quoteOTTL(pattern)+`)["level"])`+notYet)
	}
	for _, level := range logLevels {
		number := "SEVERITY_NUMBER_" + level.text
		statements = append(statements,
			`set(severity_number, `+number+`) where IsMatch(cache["level"], `+quoteOTTL("^(?i:"+strings.Join(level.names, "|")+")$")+`)`,
			`set(severity_text, `+quoteOTTL(level.text)+`) where severity_number == `+number)
	}
	return statements
}

// quoteOTTL 写成转换语句里的字符串：反斜杠与引号要转义，$ 要写成 $$（采集器先把配置里的 $ 当成变量展开）
func quoteOTTL(value string) string { return literal(strconv.Quote(value)) }
