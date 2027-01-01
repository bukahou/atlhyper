package middleware

import (
	"cmp"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
)

// 要账号才看得到状态的几种，账号由用户放在 Station 那个命名空间的一个 Secret 里，挂进 Station 的 Pod。
// 一套几项，键是 种类.命名空间.名字.哪一项：
//
//	postgresql.shop.orders-db.username
//	postgresql.shop.orders-db.password
//	postgresql.shop.orders-db.tls        可以不写；写 true 是要加密的连接
//
// 名字是页面上那一套的名字。命名空间里不会有点，名字里可以有，所以从两头拆。

const (
	// AccountsSecret 放账号的 Secret 叫什么：安装包、说明书、页面给的命令都是这一个
	AccountsSecret = "atlhyper-middleware"
	// PlaceholderPassword 给用户抄的命令里密码的占位；原样抄进来的当成没有换
	PlaceholderPassword = "CHANGE_ME"
)

const (
	fieldUsername = "username"
	fieldPassword = "password"
	fieldTLS      = "tls"
)

// 一份账号写得哪里不对
const (
	AccountNoUsername  = "no_username"
	AccountNoPassword  = "no_password"
	AccountPlaceholder = "placeholder" // 还是占位的密码
	AccountWhitespace  = "whitespace"  // 用户名或密码的头尾有空格、换行：多半是从文件建 Secret 时带进来的
	AccountBadTLS      = "bad_tls"     // tls 不是 true 也不是 false
)

// Password 不论怎么打印、写成 JSON、写进日志都不出原文；要用时写明 string(p)
type Password string

const hidden = "（不显示）"

func (Password) String() string               { return hidden }
func (Password) GoString() string             { return hidden }
func (Password) MarshalText() ([]byte, error) { return []byte(hidden), nil }
func (Password) LogValue() slog.Value         { return slog.StringValue(hidden) }

// Account 一套的只读账号
type Account struct {
	Kind, Namespace, Name string
	Username              string
	Password              Password
	TLS                   bool
	Problem               string // 写得哪里不对（Account*）；没有不对为空
}

// Key 这一份在 Secret 里的几项共同的前半段
func (a Account) Key() string { return AccountKey(a.Kind, a.Namespace, a.Name) }

// AccountKey 一套的账号在 Secret 里的键的前半段
func AccountKey(kind, namespace, name string) string { return kind + "." + namespace + "." + name }

// kindsWithAccount 收得了要账号的哪几种
var kindsWithAccount = []string{KindPostgreSQL, KindMySQL, KindRedis}

// ParseAccounts 从 Secret 的各项里认出一份份账号，照键的先后。认不出是哪一套的键只给个数，不给名字：里面写的是什么说不准
func ParseAccounts(values map[string]string) (accounts []Account, unrecognized int) {
	byKey := map[string]*Account{}
	fields := map[string]map[string]string{}
	for key, value := range values {
		parts := strings.SplitN(key, ".", 3)
		if len(parts) != 3 || !slices.Contains(kindsWithAccount, parts[0]) {
			unrecognized++
			continue
		}
		at := strings.LastIndex(parts[2], ".")
		if at < 1 || parts[1] == "" || !slices.Contains([]string{fieldUsername, fieldPassword, fieldTLS}, parts[2][at+1:]) {
			unrecognized++
			continue
		}
		one := &Account{Kind: parts[0], Namespace: parts[1], Name: parts[2][:at]}
		if byKey[one.Key()] == nil {
			byKey[one.Key()], fields[one.Key()] = one, map[string]string{}
		}
		fields[one.Key()][parts[2][at+1:]] = value
	}
	for key, one := range byKey {
		one.fill(fields[key])
		accounts = append(accounts, *one)
	}
	slices.SortFunc(accounts, func(a, b Account) int { return cmp.Compare(a.Key(), b.Key()) })
	return accounts, unrecognized
}

func (a *Account) fill(fields map[string]string) {
	username, password, tls := fields[fieldUsername], fields[fieldPassword], strings.TrimSpace(fields[fieldTLS])
	a.Username, a.Password, a.TLS = username, Password(password), tls == "true"
	switch {
	case username == "" && a.Kind != KindRedis: // Redis 只写密码是默认的那个用户
		a.Problem = AccountNoUsername
	case password == "":
		a.Problem = AccountNoPassword
	case password == PlaceholderPassword:
		a.Problem = AccountPlaceholder
	case strings.TrimSpace(username) != username || strings.TrimSpace(password) != password || strings.ContainsAny(username+password, "\r\n\x00"):
		a.Problem = AccountWhitespace
	case tls != "" && tls != "true" && tls != "false":
		a.Problem = AccountBadTLS
	}
}

// AccountRule 采集器的规则：role 里归这份账号管的那几个 Pod。
//
// 名字怎么来的与 Station 合成一套时一样（service/middleware 的 groupOf）：Operator 写的集群名，或工作负载的名字。
// 采集器看不到 Pod 归哪个工作负载，只能照 K8s 给 Pod 起名的规矩认：名字-序号（StatefulSet）、名字-模板的摘要-五位（Deployment）、名字-五位（DaemonSet）
func (a Account) AccountRule(role string) string {
	return RuleOf(role).Expression() + " && " + a.owns()
}

func (a Account) owns() string {
	return fmt.Sprintf(`(pod.namespace == %q && (pod.labels["cnpg.io/cluster"] == %q || pod.name == %q || (pod.labels["pod-template-hash"] != "" && pod.name startsWith (%q + pod.labels["pod-template-hash"] + "-")) || ((pod.labels["pod-template-hash"] ?? "") == "" && pod.name matches %q)))`,
		a.Namespace, a.Name, a.Name, a.Name+"-", `^`+regexp.QuoteMeta(a.Name)+`-([0-9]+|[bcdfghjklmnpqrstvwxz2456789]{5})$`)
}

// RuleWithout role 里不归任何一份账号管的
func RuleWithout(role string, accounts []Account) string {
	rule := RuleOf(role).Expression()
	for _, a := range accounts {
		rule += " && !" + a.owns()
	}
	return rule
}
