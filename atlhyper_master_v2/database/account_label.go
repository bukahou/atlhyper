package database

import (
	"strconv"
	"strings"
	"unicode"
)

// Label 这个账号怎么称呼：审计、变更、对话、方案里「谁」一律写它，只有这一处。
//
// 本地账号与服务账号就是用户名。第三方账号没有用户名，它的名字是本人在上游随便填的（可以叫 admin），
// 所以后面总带上游名：「Alice (google)」，用户名里不会有括号与空格，和哪个本地账号都分得开；没有名字的写编号「#12 (google)」。
// ⛔ 不用邮箱代替名字：有的页面不登录也看得到
func (u *User) Label() string {
	if u.Kind != UserKindSocial {
		return u.Username
	}
	name := readableName(u.DisplayName)
	if name == "" {
		name = readableName(u.Username) // 以前建的第三方账号有用户名
	}
	if name == "" {
		name = "#" + strconv.FormatInt(u.ID, 10)
	}
	upstream := u.Upstream
	if upstream == "" {
		upstream = "external"
	}
	return name + " (" + upstream + ")"
}

// FriendlyLabel 同 Label，本地账号与服务账号有显示名时用显示名（事件的处理人、成员列表、侧栏这些给人看的地方）
func (u *User) FriendlyLabel() string {
	if u.Kind != UserKindSocial && u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Label()
}

// readableName 去掉看不见的字符（控制字符、改变书写方向的、零宽的），两头的空白也去掉：
// 名字是外人填的，这些字符能让后面的上游名看起来像在别处，或让名字看起来是空的
func readableName(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != zeroWidthJoiner {
			return -1
		}
		return r
	}, name))
}

// zeroWidthJoiner 把几个表情连成一个（如一家人），留着
const zeroWidthJoiner = '\u200d'
