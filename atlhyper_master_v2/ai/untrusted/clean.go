package untrusted

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// maxLineRunes 一行（或 JSON 里一段连续的文字）最多留多少个字符
const maxLineRunes = 3000

// lineSlack 只超出这么多个字符时不截：截掉的还没有注明的话长，已截过、带着注明的一行也落在这里面，再过一遍不变
const lineSlack = 100

// symbol 文本里的一个字符：直接写的，或 JSON 字符串里的一个转义（\n、\"、\u001b）
type symbol struct {
	r       rune
	raw     string // 原来的写法
	escaped bool
}

// nextSymbol text 开头的一个字符。JSON 转义按它代表的字符算；不认识的反斜杠写法按两个字符原样留
func nextSymbol(text string) symbol {
	if text[0] == '\\' && len(text) > 1 {
		if text[1] == 'u' {
			if r, size := unicodeEscape(text); size > 0 {
				return symbol{r: r, raw: text[:size], escaped: true}
			}
		}
		_, size := utf8.DecodeRuneInString(text[1:])
		r := rune('\\')
		if text[1] == 'n' {
			r = '\n'
		}
		return symbol{r: r, raw: text[:1+size], escaped: true}
	}
	r, size := utf8.DecodeRuneInString(text)
	return symbol{r: r, raw: text[:size]}
}

// unicodeEscape 开头的 \uXXXX（一对代理算一个字符）；不是时 size 为 0
func unicodeEscape(text string) (r rune, size int) {
	unit := func(s string) (rune, bool) {
		if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
			return 0, false
		}
		n, err := strconv.ParseUint(s[2:6], 16, 16)
		return rune(n), err == nil
	}
	first, ok := unit(text)
	if !ok {
		return 0, 0
	}
	if utf16.IsSurrogate(first) {
		if second, ok := unit(text[6:]); ok {
			if pair := utf16.DecodeRune(first, second); pair != unicode.ReplacementChar {
				return pair, 12
			}
		}
	}
	return first, 6
}

// invisible 显示不出来的字符：控制字符、格式字符（零宽、改变书写方向、标签字符）、变体选择符。
// 换行、制表与表情用的两个变体选择符不算
func invisible(r rune) bool {
	switch r {
	case '\t', '\n', '\r', '\uFE0E', '\uFE0F':
		return false
	}
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// emojiJoiner 把几个表情连成一个的连接符（👨‍💻）；不在两个表情之间时照看不见的字符处理
const emojiJoiner = '\u200D'

// emojiPart 能放在连接符两边的：表情本身、肤色、表情用的变体选择符
func emojiPart(r rune) bool {
	return r == '\uFE0F' || r >= 0x1F3FB && r <= 0x1F3FF || unicode.Is(unicode.So, r)
}

// HideInvisible 看不见的字符换成「〔N 个看不见的字符〕」。终端的颜色序列与文件开头的 BOM 直接去掉，不注明（只管显示，日志里很常见）
func HideInvisible(text string) string {
	return replaceInvisible(text, func(n int) string { return fmt.Sprintf("〔%d 个看不见的字符〕", n) })
}

// replaceInvisible 连着的 n 个看不见的字符换成 note(n)
func replaceInvisible(text string, note func(n int) string) string {
	if !hasInvisible(text) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	hidden := 0
	flush := func() {
		if hidden > 0 {
			b.WriteString(note(hidden))
			hidden = 0
		}
	}
	last := rune(0) // 刚写出去的一个字符
	for rest := text; rest != ""; {
		s := nextSymbol(rest)
		if s.r == 0x1b {
			if n := colorSequence(rest, len(s.raw)); n > 0 {
				rest = rest[n:]
				continue
			}
		}
		rest = rest[len(s.raw):]
		switch {
		case s.r == '\uFEFF' && b.Len() == 0:
		case invisible(s.r) && !(s.r == emojiJoiner && hidden == 0 && emojiPart(last) && rest != "" && emojiPart(nextSymbol(rest).r)):
			hidden++
		default:
			flush()
			b.WriteString(s.raw)
			last = s.r
		}
	}
	flush()
	return b.String()
}

// hasInvisible 有没有要换的（多数文本没有，原样返回）
func hasInvisible(text string) bool {
	for rest := text; rest != ""; {
		s := nextSymbol(rest)
		if invisible(s.r) {
			return true
		}
		rest = rest[len(s.raw):]
	}
	return false
}

// colorSequence 从转义符起的一段终端控制序列（ESC [ 参数 结尾字母）有多长；不是时为 0
func colorSequence(text string, escape int) int {
	i := escape
	if i >= len(text) || text[i] != '[' {
		return 0
	}
	for i++; i < len(text) && i < escape+32; i++ {
		switch c := text[i]; {
		case c >= 0x40 && c <= 0x7e:
			return i + 1
		case c < 0x20 || c > 0x3f:
			return 0
		}
	}
	return 0
}

// CutLongLines 太长的一行只留开头，注明后面还有多少字。换行、没转义的引号与括号都从头数：
// JSON 里数的是一段连续的文字，不是整份 JSON
func CutLongLines(text string) string {
	if len(text) <= maxLineRunes {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	n, cut := 0, 0
	var over strings.Builder // 刚超出的那一小段：最后只超出一点时照样留着
	flush := func() {
		if cut > lineSlack {
			fmt.Fprintf(&b, "…〔这一行太长，后面 %d 个字没有给〕", cut)
		} else {
			b.WriteString(over.String())
		}
		n, cut = 0, 0
		over.Reset()
	}
	for rest := text; rest != ""; {
		s := nextSymbol(rest)
		rest = rest[len(s.raw):]
		switch {
		case s.r == '\n' || !s.escaped && strings.ContainsRune(`"[]{}`, s.r):
			flush()
		case n >= maxLineRunes:
			if cut++; cut <= lineSlack {
				over.WriteString(s.raw)
			}
			continue
		default:
			n++
		}
		b.WriteString(s.raw)
	}
	flush()
	return b.String()
}
