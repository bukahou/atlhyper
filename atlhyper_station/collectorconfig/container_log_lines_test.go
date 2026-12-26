package collectorconfig

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/model_v3/log"
)

// ──────────────────────────────────────────────────────────────
// 级别
// ──────────────────────────────────────────────────────────────
//
// 测试里起不了采集器：把生成的语句逐条照 OTTL 的意思做一遍（contrib v0.151.0 的 pkg/ottl），正则用 Go 的 regexp 真的跑，
// 与采集器是同一个库。出现这里不认识的写法时测试失败，要先照源码补上

var (
	parseJSON   = regexp.MustCompile(`^set\(cache\["json"\], ParseJSON\(body\)\) where IsMatch\(body, ("(?:\\.|[^"\\])*")\)$`)
	jsonField   = regexp.MustCompile(`^set\(cache\["level"\], cache\["json"\]\[("(?:\\.|[^"\\])*")\]\) where cache\["level"\] == nil$`)
	extracted   = regexp.MustCompile(`^set\(cache\["level"\], ExtractPatterns\(body, ("(?:\\.|[^"\\])*")\)\["level"\]\) where cache\["level"\] == nil$`)
	numbered    = regexp.MustCompile(`^set\(severity_number, SEVERITY_NUMBER_([A-Z]+)\) where IsMatch\(cache\["level"\], ("(?:\\.|[^"\\])*")\)$`)
	named       = regexp.MustCompile(`^set\(severity_text, ("[A-Z]+")\) where severity_number == SEVERITY_NUMBER_([A-Z]+)$`)
	dropsKey    = regexp.MustCompile(`^delete_key\(attributes, "(?:logtag|log\.file\.path)"\)$`)
	levelSource = logParams().layout().Processors[processorContainerLogs].(transform)
)

// ottlString 配置里的一个字符串字面量，采集器读到的是什么：先展开 $，再按 Go 的写法去掉引号
func ottlString(t *testing.T, literal string) string {
	t.Helper()
	if strings.Contains(strings.ReplaceAll(literal, "$$", ""), "${") {
		t.Fatalf("%s 会被当成变量展开", literal)
	}
	value, err := strconv.Unquote(strings.ReplaceAll(literal, "$$", "$"))
	if err != nil {
		t.Fatalf("字符串 %s：%v", literal, err)
	}
	return value
}

// likeString IsMatch 的第一个参数：不是字符串的先变成字符串
func likeString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	content, _ := json.Marshal(value)
	return string(content)
}

// severityOf 一行日志入库之后的级别：文字与 OTel 的级别名（空的 = 没有）
func severityOf(t *testing.T, body string) (text, number string) {
	t.Helper()
	if len(levelSource.Metrics) > 0 || len(levelSource.Logs) != 1 || levelSource.Logs[0].Context != "log" {
		t.Fatal("语句的分组变了，这里的模拟要跟着改")
	}
	var fields map[string]any // cache["json"]
	var level any             // cache["level"]
	for _, statement := range levelSource.Logs[0].Statements {
		if m := parseJSON.FindStringSubmatch(statement); m != nil {
			if regexp.MustCompile(ottlString(t, m[1])).MatchString(body) && json.Unmarshal([]byte(body), &fields) != nil {
				fields = nil // 解析不了时这一条语句不起作用
			}
		} else if m := jsonField.FindStringSubmatch(statement); m != nil {
			if level == nil {
				level = fields[ottlString(t, m[1])]
			}
		} else if m := extracted.FindStringSubmatch(statement); m != nil {
			pattern := regexp.MustCompile(ottlString(t, m[1]))
			if found := pattern.FindStringSubmatch(body); level == nil && found != nil {
				level = found[pattern.SubexpIndex("level")]
			}
		} else if m := numbered.FindStringSubmatch(statement); m != nil {
			if level != nil && regexp.MustCompile(ottlString(t, m[2])).MatchString(likeString(level)) {
				number = m[1]
			}
		} else if m := named.FindStringSubmatch(statement); m != nil {
			if number == m[2] {
				text = ottlString(t, m[1])
			}
		} else if !dropsKey.MatchString(statement) {
			t.Fatalf("不认识的语句，这里的模拟要跟着改：%s", statement)
		}
	}
	return text, number
}

func TestContainerLogs_Level(t *testing.T) {
	for body, want := range map[string]string{
		// 行首 [时间] [级别]
		`[2026/12/26 11:16:11.951 +00:00] [INFO] [index.go:214] ["compact tree index"] [revision=64]`: "INFO",
		`[2026/12/26 11:16:11.951 +00:00] [WARN] [retry.go:62] ["retrying of unary invoker failed"]`:  "WARN",
		`[2026/12/26 11:16:11.951 +00:00] [ERROR] [store.rs:88] ["ok"]`:                               "ERROR",
		`[2026/12/26 11:16:11.951 +00:00] [FATAL] [lib.rs:12] ["stop"]`:                               "FATAL",
		`[2026-12-26T11:16:11,951][WARN ][o.e.m.j.JvmGcMonitorService] [node-1] overhead`:             "WARN",
		`[2026-12-26 11:16:11] [warning] worker 3 is slow`:                                            "WARN",
		`[2026/12/26 11:16:11] [main] ERROR failed`:                                                   "", // 第二个方括号里不是级别
		`[GIN] 2026/12/26 - 11:16:11 | 500 | 1.2ms | GET "/error"`:                                    "",
		`[INFO] [2026/12/26 11:16:11] ready`:                                                          "",
		// klog 的行首
		`I1226 11:16:11.951614       1 leaderelection.go:257] successfully acquired lease`: "INFO",
		`W1226 11:16:11.951614   12345 reflector.go:561] watch closed`:                     "WARN",
		`E1226 11:16:11.951614       1 controller.go:114] "Unhandled Error" err="timeout"`: "ERROR",
		`F1226 11:16:11.951614       1 main.go:20] cannot start`:                           "FATAL",
		`E1226 is the build number`: "",
		// 键=值
		`time="2026-12-26T11:16:11Z" level=warning msg="slow request"`:               "WARN",
		`time=2026-12-26T11:16:11.951Z level=ERROR msg="write failed" err="a \"b\""`: "ERROR",
		`ts=2026-12-26T11:16:11Z caller=main.go:12 lvl=dbug msg=x`:                   "", // 没见过的写法不猜
		`ts=2026-12-26T11:16:11Z caller=main.go:12 lvl=debug msg=x`:                  "DEBUG",
		`level="info" msg="severity=error in text"`:                                  "INFO", // 认最前面的那一个
		`msg="say \"hi\"" severity=crit`:                                             "ERROR",
		`could not parse level=error from the query`:                                 "", // 一句话里出现的不算
		`msg=start levels=error`:                                                     "",
		// JSON 的级别字段
		`{"level":"info","ts":1766747771.9,"msg":"[2026/12/26 11:16:11] [ERROR]"}`: "INFO",
		`{"time":"2026-12-26T11:16:11Z","severity":"ERROR","message":"x"}`:         "ERROR",
		`{"@timestamp":"2026-12-26T11:16:11Z","log.level":"WARN","message":"x"}`:   "WARN",
		`{"levelname": "CRITICAL", "message": "x"}`:                                "FATAL",
		`{"level":"SEVERE","message":"x"}`:                                         "ERROR",
		`{"level":"notice"}`:                                                       "INFO",
		`{"level":30,"msg":"error"}`:                                               "", // 数字的含义各家不同
		`{"level":{"value":"error"}}`:                                              "",
		`{"context":{"level":"error"},"msg":"x"}`:                                  "", // 里面一层的不是这一行的
		`{"msg":"level=error"}`:                                                    "",
		`{"level":"error","msg":"cut in the mid`:                                   "", // 断开的 JSON
		// 没有级别的
		``: "",
		`panic: runtime error: index out of range`:           "",
		`ERROR: something failed`:                            "",
		`        at com.example.Shop.checkout(Shop.java:42)`: "",
		`Caused by: java.lang.IllegalStateException: error`:  "",
	} {
		text, number := severityOf(t, body)
		if text != want {
			t.Errorf("%s\n认成 %q，要 %q", body, text, want)
		}
		if text != number {
			t.Errorf("%s\n级别的文字 %q 与数字 %q 对不上", body, text, number)
		}
	}
}

// 入库的取值要在查询那一端认的范围里，否则那一级在概览里会归零
func TestContainerLogs_LevelNamesAreExpected(t *testing.T) {
	for _, body := range []string{"trace", "Debug", "info", "Warning", "err", "fatal"} {
		text, _ := severityOf(t, `level=`+body)
		if !slices.Contains(log.ExpectedSeverityTexts, text) {
			t.Errorf("level=%s 入库成 %q，查询只认 %q", body, text, log.ExpectedSeverityTexts)
		}
	}
}

// ──────────────────────────────────────────────────────────────
// 正文：一个字不改
// ──────────────────────────────────────────────────────────────

// 运行时写在文件里的一行：时间、标准输出还是标准错误、P（后面还有）或 F（完了）。
// 写法抄自 pkg/stanza/operator/parser/container/parser.go（contrib v0.151.0）
var (
	crioLine       = regexp.MustCompile("^(?P<time>[^ Z]+) (?P<stream>stdout|stderr) (?P<logtag>[^ ]*) ?(?P<log>.*)$")
	containerdLine = regexp.MustCompile("^(?P<time>[^ ^Z]+Z) (?P<stream>stdout|stderr) (?P<logtag>[^ ]*) ?(?P<log>.*)$")
)

// writeLikeRuntime 一行按 chunk 字节断成几段写进文件
func writeLikeRuntime(line, at string, chunk int) (out [][]byte) {
	for len(line) > chunk {
		out = append(out, []byte(at+" stdout P "+line[:chunk]))
		line = line[chunk:]
	}
	return append(out, []byte(at+" stdout F "+line))
}

// storedBodies 按接收器的设置读这几行、把断开的接回去，得到入库的几条正文
func storedBodies(t *testing.T, r fileLogReceiver, lines [][]byte) (bodies []string) {
	t.Helper()
	const space = " \t\r\n"
	joined := ""
	for _, line := range lines {
		if !r.KeepTrailing {
			line = bytes.TrimRight(line, space)
		}
		if !r.KeepLeading {
			line = bytes.TrimLeft(line, space)
		}
		if len(line) > r.MaxLine {
			line = line[:r.MaxLine]
		}
		text := string(line)
		if r.Encoding != "utf-8-raw" {
			text = strings.ToValidUTF8(text, "\uFFFD")
		}
		pattern := crioLine
		m := pattern.FindStringSubmatch(text)
		if m == nil {
			pattern = containerdLine
			m = pattern.FindStringSubmatch(text)
		}
		if m == nil {
			t.Errorf("认不出这一行：%q", text)
			continue
		}
		joined += m[pattern.SubexpIndex("log")]
		if m[pattern.SubexpIndex("logtag")] == "F" || len(joined) > r.Operators[0].MaxLogSize {
			bodies, joined = append(bodies, joined), ""
		}
	}
	return bodies
}

func TestContainerLogs_BodyIsTheOriginalLine(t *testing.T) {
	const chunk = 16 // 断得很碎，好让断开处落在空格与汉字中间
	for name, line := range map[string]string{
		"普通的一行":      `[2026/12/26 11:16:11.951 +00:00] [INFO] [index.go:214] ["compact tree index"]`,
		"行首行尾有空白":    "    at com.example.Shop.checkout(Shop.java:42)\t  ",
		"断开处是空格":     "0123456789abcde  0123456789abcde ",
		"断开处在一个字的中间": "库存不足，下单失败，请稍后再试一次",
		"空行":         "",
	} {
		for _, at := range []string{"2026-12-26T11:16:11.951614142Z", "2026-12-26T20:16:11.951614142+09:00"} {
			if got := storedBodies(t, fileLog(t), writeLikeRuntime(line, at, chunk)); len(got) != 1 || got[0] != line {
				t.Errorf("%s（%s）：\n入库 %q\n原来 %q", name, at, got, line)
			}
		}
	}

	// 对照：照默认的设置读，这几行里有的会变样，上面的比较才说明得了什么
	plain := fileLog(t)
	plain.KeepLeading, plain.KeepTrailing, plain.Encoding = false, false, "utf-8"
	for _, line := range []string{"0123456789abcde  0123456789abcde ", "库存不足，下单失败，请稍后再试一次"} {
		if got := storedBodies(t, plain, writeLikeRuntime(line, "2026-12-26T11:16:11Z", chunk)); len(got) == 1 && got[0] == line {
			t.Errorf("默认的设置下 %q 也没变样", line)
		}
	}
}

// 太长的一行断成几条，连起来还是原来的内容
func TestContainerLogs_VeryLongLine(t *testing.T) {
	const chunk = 16 << 10 // containerd 的默认值
	line := strings.Repeat("0123456789abcdef", 20<<10/2)
	got := storedBodies(t, fileLog(t), writeLikeRuntime(line, "2026-12-26T11:16:11.951614142Z", chunk))
	if strings.Join(got, "") != line {
		t.Errorf("%d 字节的一行入库后只剩 %d 字节", len(line), len(strings.Join(got, "")))
	}
	if len(got) < 2 {
		t.Errorf("%d 字节的一行没有断开", len(line))
	}
	for _, body := range got {
		if len(body) > fileLog(t).Operators[0].MaxLogSize+chunk {
			t.Errorf("一条 %d 字节，超过了上限", len(body))
		}
	}
}

// 处理时不碰正文
func TestContainerLogs_StatementsLeaveBodyAlone(t *testing.T) {
	for _, statement := range levelSource.Logs[0].Statements {
		target, _, _ := strings.Cut(statement[strings.Index(statement, "(")+1:], ",")
		if strings.HasPrefix(strings.TrimPrefix(target, "log."), "body") {
			t.Errorf("改了正文：%s", statement)
		}
	}
}
