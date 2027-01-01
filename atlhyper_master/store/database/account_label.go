package database

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// 这个账号怎么称呼，只有这一处。四个名字分两种场合、两种写法：
//
//	                      会给到外面的（通知、模型、外部程序）  要登录才看得到（页面、审计）
//	记「谁」                Label                            LabelInside
//	给人看                  FriendlyLabel                    FriendlyLabelInside
//
// 差别只在没有名字、也没有账号名的人：外面写编号「#12」，里面写邮箱（没有邮箱的还是编号）。⛔ 邮箱不给没登录的人看，也不给模型与外部程序；
// 写进日志时用 logger.KeyActor（那一项不导出）。
//
// 记进库里、会被别处拿去用的「谁」（事件的处理人与时间线、方案、调查是谁点的）存外面的写法；网页的接口交出去时按 NumberedLabel 换成里面的写法。
//
// 有用户名的本地账号与服务账号就是用户名。别的人没有用户名，名字是本人随便填的（可以叫 admin），所以后面总带着括号：
// 第三方账号带上游名「Alice (google)」，本地账号带编号「Alice (#12)」。用户名里不会有括号与空格，和哪个账号都分得开。
// 给人看的写法，本地账号与服务账号有显示名时直接用显示名（自己改名字时不许和别人的一样，见 NameTaken）

// Label 审计、变更、方案里「谁」的写法，不登录也看得到的地方用
func (u *User) Label() string { return u.label(u.number()) }

// LabelInside 同 Label，没有名字的写邮箱。⛔ 只用在要登录才看得到的地方
func (u *User) LabelInside() string { return u.label(cmp.Or(u.Email, u.Username, u.number())) }

// FriendlyLabel 给人看的写法，不登录也看得到的地方用
func (u *User) FriendlyLabel() string { return u.friendlyLabel(u.number()) }

// FriendlyLabelInside 同 FriendlyLabel，没有名字的写邮箱（事件的处理人、成员列表、侧栏）。⛔ 只用在要登录才看得到的地方
func (u *User) FriendlyLabelInside() string {
	return u.friendlyLabel(cmp.Or(u.Email, u.Username, u.number()))
}

func (u *User) number() string { return "#" + strconv.FormatInt(u.ID, 10) }

// notAName 名字那一栏里填的是一个邮箱、或写得像编号：有的登录服务把邮箱当名字给
var notAName = regexp.MustCompile(`^\S+@\S+$|^#\d+$`)

// nameOf 名字；填的不是名字时当成没有
func nameOf(field string) string {
	if name := ReadableName(field); !notAName.MatchString(name) {
		return name
	}
	return ""
}

var numberedLabel = regexp.MustCompile(`^#(\d+)(?: \([^()]+\))?$`)

// NumberedLabel Label 写成编号的（没有名字的人）是哪一个账号；别的写法 ok 为假
func NumberedLabel(label string) (id int64, ok bool) {
	m := numberedLabel.FindStringSubmatch(label)
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	return id, err == nil
}

// label nameless 没有名字、也没有账号名时写什么
func (u *User) label(nameless string) string {
	name := nameOf(u.DisplayName)
	if u.Kind != UserKindSocial {
		switch {
		case nameOf(u.Username) != "": // 以前的账号名可以是邮箱
			return u.Username
		case name != "":
			return name + " (" + u.number() + ")"
		}
		return nameless
	}
	name = cmp.Or(name, nameOf(u.Username), nameless) // 以前建的第三方账号有用户名
	return name + " (" + cmp.Or(u.Upstream, "external") + ")"
}

func (u *User) friendlyLabel(nameless string) string {
	if name := nameOf(u.DisplayName); u.Kind != UserKindSocial && name != "" {
		return name
	}
	return u.label(nameless)
}

// SystemName AtlHyper 自己做的事，「谁」写它
const SystemName = "atlhyper"

// looksLikeALabel 「Alice (google)」「Alice（ops）」「#12」「alice@example.com」：别的账号会这样写出来
var looksLikeALabel = regexp.MustCompile(`[(（][^()（）]*[)）]$|^#\d+$|@`)

// NameReserved 自己给自己起的名字不许是这几种：看着像另一个账号的写法，或是系统自己
func NameReserved(name string) bool {
	return looksLikeALabel.MatchString(name) || strings.EqualFold(name, SystemName)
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
