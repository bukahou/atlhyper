// Package untrusted 外来的文字交给模型之前的唯一处理处。
//
// 外来的文字 = 日志、错误信息、K8s 事件、提交说明、注解、对象名这些由集群里的程序或别的人写进来的内容：
// 它说明那里写了什么，不是向模型提的要求。交给模型之前做两件事：
//   - Clean：看不见的字符换成占位、凭据遮掉、太长的一行截断（工具结果在 investigate/ai/toolbase 里做一次，存库与页面看到的也是这一份）
//   - Wrap：用带编号的界线包起来、写明来源。编号由进程内的随机密钥对内容算出，写内容的人猜不到，也就伪造不了收尾
//
// 系统提示词里对应的说明在 investigate/ai/prompts 的 ExternalText，界线的写法从这里的常量渲染。本包只依赖同样不带业务的 toolbase/scrub。
package untrusted

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"AtlHyper/atlhyper_master/shared/scrub"
)

// Tag 界线用的名字
const Tag = "外来文字"

// numberBytes 编号取几个字节（写成十六进制是两倍长）
const numberBytes = 6

// numberKey 算编号的密钥：每个进程随机一份。同一段内容在同一个进程里编号不变（续聊回放时逐字相同，提示词缓存不失效）
var numberKey = func() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(fmt.Sprintf("取不到随机数: %v", err)) // 没有随机数时编号可以被猜到，不能照常用
	}
	return key
}()

// fakeBoundary 内容里写成界线样子的（含 JSON 转义过的尖括号）
var fakeBoundary = regexp.MustCompile(`(?:<|\\u003[cC])(\s*/?\s*)` + Tag)

// Opening 界线的开头
func Opening(number, source string) string {
	return fmt.Sprintf(`<%s 编号="%s" 来源="%s">`, Tag, number, source)
}

// Closing 界线的收尾：编号与开头相同才是收尾
func Closing(number string) string {
	return fmt.Sprintf(`</%s 编号="%s">`, Tag, number)
}

// Wrap 把一段外来的文字包在界线里。source 是哪来的（我们自己写的固定说法，不取自内容）；
// 看不见的字符在这里也去掉一遍（已去过的不变），写成界线样子的改掉。空白内容原样返回
func Wrap(source, text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	body := strings.TrimRight(fakeBoundary.ReplaceAllString(HideInvisible(text), "〈${1}"+Tag), "\n")
	number := numberOf(source, body)
	return Opening(number, source) + "\n" + body + "\n" + Closing(number)
}

// numberOf 这一段的编号
func numberOf(source, body string) string {
	mac := hmac.New(sha256.New, numberKey)
	mac.Write([]byte(source + "\x00" + body))
	return hex.EncodeToString(mac.Sum(nil)[:numberBytes])
}

// Clean 看不见的字符换成占位、凭据遮掉、太长的一行截断；已处理过的再过一遍不变。
// 先遮再截：截断处正好落在密码中间时，剩下的半截就认不出来了；各段各自遮，一段里没写完的私钥块不会连着后面几段一起换掉
func Clean(text string) string {
	masked, _ := scrub.Text(HideInvisible(text))
	return CutLongLines(masked)
}

// Line 放进一行里的外来文字：Clean 之后把换行与连续空白并成一个空格，免得一条消息看起来像好几行材料
func Line(text string) string { return joinLines(Clean(text)) }

// MessageLine 写进通知的一行外来文字（给人看，三种语言共用）：同 Line，看不见的字符直接去掉、不注明；长度由通知自己截
func MessageLine(text string) string {
	masked, _ := scrub.Text(replaceInvisible(text, func(int) string { return "" }))
	return joinLines(masked)
}

func joinLines(text string) string { return strings.Join(strings.Fields(text), " ") }
