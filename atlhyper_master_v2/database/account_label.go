package database

import (
	"strconv"
	"strings"
	"unicode"
)

// Label 这个账号怎么称呼：审计、变更、对话、方案里「谁」一律写它，只有这一处。
//
// 有用户名的本地账号与服务账号就是用户名。别的人没有用户名，名字是本人随便填的（可以叫 admin），所以后面总带着括号：
// 第三方账号带上游名「Alice (google)」，本地账号带编号「Alice (#12)」。用户名里不会有括号与空格，和哪个账号都分得开。
// 没有名字的写编号「#12 (google)」「#12」。
// ⛔ 不用邮箱代替名字：有的页面不登录也看得到
func (u *User) Label() string {
	name, number := ReadableName(u.DisplayName), "#"+strconv.FormatInt(u.ID, 10)
	if u.Kind != UserKindSocial {
		switch {
		case u.Username != "":
			return u.Username
		case name != "":
			return name + " (" + number + ")"
		}
		return number
	}
	if name == "" {
		name = ReadableName(u.Username) // 以前建的第三方账号有用户名
	}
	if name == "" {
		name = number
	}
	upstream := u.Upstream
	if upstream == "" {
		upstream = "external"
	}
	return name + " (" + upstream + ")"
}

// FriendlyLabel 同 Label，本地账号与服务账号有显示名时用显示名（事件的处理人、成员列表、侧栏这些给人看的地方）
func (u *User) FriendlyLabel() string {
	if name := ReadableName(u.DisplayName); u.Kind != UserKindSocial && name != "" {
		return name
	}
	return u.Label()
}

// ManagedLabel 同 Label，只有编号的写邮箱：管理员对名单上的人做了什么（审计的对象）。加进名单、还没注册的人只有邮箱认得出来。
// ⛔ 只用在要登录才看得到的地方
func (u *User) ManagedLabel() string {
	if label := u.Label(); u.Email == "" || label != "#"+strconv.FormatInt(u.ID, 10) {
		return label
	}
	return u.Email
}

// ReadableName 去掉看不见的字符（控制字符、换行、改变书写方向的、零宽的），两头的空白也去掉：
// 名字是外人填的，这些字符能让后面的上游名看起来像在别处，或让名字看起来是空的
func ReadableName(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) || unicode.Is(unicode.Cf, r) && r != zeroWidthJoiner {
			return -1
		}
		return r
	}, name))
}

// zeroWidthJoiner 把几个表情连成一个（如一家人），留着
const zeroWidthJoiner = '\u200d'
