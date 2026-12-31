package collectorconfig

import (
	"encoding/base64"
	"strings"

	"AtlHyper/model_v3/middleware"
)

// MiddlewareAccounts 要账号的那几套。
//
// 配置只留在内存里时（MiddlewareParams）不给 Dir，用户名与密码直接写在配置里，换了账号重起那一份。
// 配置写成文件时，里面只写「从 Dir 里的哪个文件读」。Dir 不是挂进来的 Secret 本身，是生成配置的那一步另抄的一份：Secret 随时会改、会删，采集器单独重启一次时
// 读的要是它，少一个文件就起不来，别的数据也跟着断。抄的那一份与配置同时生成，一直对得上
type MiddlewareAccounts struct {
	Dir  string
	List []middleware.Account
}

// accountFiles 一份账号抄成哪几个文件
func accountFiles(a middleware.Account) (username, password string) {
	return a.Key() + ".username", a.Key() + ".password"
}

// AccountFiles 要抄到 Dir 里的各个文件与内容；写得不对的那几份不抄。
//
// 内容用 base64 写，读的时候再解开（见 asBase64）：采集器读进来之后还会展开两遍，先是自己的 $，再是 receiver_creator 的反引号；
// 后一遍里反斜杠转义不了自己，末尾带一个反斜杠的密码写不出来，展开失败还会把整个值写进日志
func AccountFiles(accounts []middleware.Account) map[string]string {
	files := map[string]string{}
	for _, a := range usable(accounts) {
		username, password := accountFiles(a)
		files[username], files[password] = encoded(a.Username), encoded(string(a.Password))
	}
	return files
}

func usable(accounts []middleware.Account) (out []middleware.Account) {
	for _, a := range accounts {
		if a.Problem == "" {
			out = append(out, a)
		}
	}
	return out
}

func encoded(value string) string { return base64.StdEncoding.EncodeToString([]byte(value)) }

// secret 配置里怎么写这一项：有 Dir 时从 file 读，没有时就写在这里。两种都是 base64
func (m MiddlewareAccounts) secret(file, value string) string {
	if m.Dir == "" {
		return asBase64(encoded(value))
	}
	return asBase64("${file:" + strings.TrimRight(m.Dir, "/") + "/" + file + "}")
}

// asBase64 反引号里的由 receiver_creator 算出来，算出来是文字，000123 这样的也不会变成数字
func asBase64(content string) string { return "`fromBase64(\"" + content + "\")`" }

// databaseReceive 官方的 postgresql、mysql、redis 接收器共用的几项
type databaseReceive struct {
	Endpoint           string             `json:"endpoint"`
	Username           string             `json:"username,omitempty"`
	Password           string             `json:"password"`
	CollectionInterval string             `json:"collection_interval"`
	TLS                databaseTLS        `json:"tls"`
	Metrics            map[string]enabled `json:"metrics"`
}

type databaseTLS struct {
	Insecure           bool `json:"insecure"`
	InsecureSkipVerify bool `json:"insecure_skip_verify"` // 按 Pod 的地址连，证书上写的是名字，对不上
}

// optionalMetrics 接收器默认不报、要用的那几个；默认报的里多的由 processorMiddleware 去掉
var optionalMetrics = map[string][]string{
	middleware.KindPostgreSQL: {middleware.MetricPostgresBlocksHit, middleware.MetricPostgresBlocksRead, middleware.MetricPostgresDeadlocks},
	middleware.KindMySQL:      {middleware.MetricMySQLQueries, middleware.MetricMySQLSlow},
	middleware.KindRedis:      {middleware.MetricRedisMaxMemory},
}

// roleWithAccount 要账号的那几种，数从哪个角色收
var roleWithAccount = map[string]string{
	middleware.KindPostgreSQL: middleware.RolePostgreSQL, middleware.KindMySQL: middleware.RoleMySQL, middleware.KindRedis: middleware.RoleRedis,
}

// addTo 一份账号一个模板；没有给账号的 Redis 照旧不带密码收
func (m MiddlewareAccounts) addTo(receivers map[string]receiverTemplate) {
	var redis []middleware.Account
	for _, a := range usable(m.List) {
		username, password := accountFiles(a)
		one := databaseReceive{
			Endpoint: discoveredEndpoint, Password: m.secret(password, string(a.Password)), CollectionInterval: shortDuration(middlewareInterval),
			TLS: databaseTLS{Insecure: !a.TLS, InsecureSkipVerify: true}, Metrics: map[string]enabled{},
		}
		if a.Username != "" {
			one.Username = m.secret(username, a.Username)
		}
		for _, metric := range optionalMetrics[a.Kind] {
			one.Metrics[metric] = enabled{true}
		}
		receivers[a.Kind+"/"+a.Namespace+"."+a.Name] = receiverTemplate{Rule: literal(a.AccountRule(roleWithAccount[a.Kind])), Config: one}
		if a.Kind == middleware.KindRedis {
			redis = append(redis, a)
		}
	}
	receivers["redis"] = receiverTemplate{
		Rule: literal(middleware.RuleWithout(middleware.RoleRedis, redis)),
		Config: redisReceive{
			Endpoint: discoveredEndpoint, CollectionInterval: shortDuration(middlewareInterval),
			Metrics: map[string]enabled{middleware.MetricRedisMaxMemory: {true}},
		},
	}
}
