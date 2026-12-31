package collectorconfig

import (
	"strings"

	"AtlHyper/model_v3/middleware"
)

// MiddlewareAccounts 要账号的那几套。配置里只写「从 Dir 里的哪个文件读」，用户名与密码不落在配置里。
//
// Dir 不是挂进来的 Secret 本身，是生成配置的那一步另抄的一份：Secret 随时会改、会删，采集器单独重启一次时
// 读的要是它，少一个文件就起不来，别的数据也跟着断。抄的那一份与配置同时生成，一直对得上
type MiddlewareAccounts struct {
	Dir  string
	List []middleware.Account
}

// accountFiles 一份账号抄成哪几个文件
func accountFiles(a middleware.Account) (username, password string) {
	return a.Key() + ".username", a.Key() + ".password"
}

// forReceiverCreator 采集器读进来之后还会展开两遍：先是自己的 $，再是 receiver_creator 的反引号与反斜杠。
// 密码里什么字符都可能有，抄的时候先转好，展开完还是原样
var forReceiverCreator = strings.NewReplacer(`\`, `\\`, "`", "\\`", `$`, `$$`)

// AccountFiles 要抄到 Dir 里的各个文件与内容；写得不对的那几份不抄
func AccountFiles(accounts []middleware.Account) map[string]string {
	files := map[string]string{}
	for _, a := range usable(accounts) {
		username, password := accountFiles(a)
		files[username], files[password] = forReceiverCreator.Replace(a.Username), forReceiverCreator.Replace(string(a.Password))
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

// fromFile 采集器把整个值都是 ${file:…} 的照 YAML 认类型，000123 会变成数字；前面加一个空的表达式，它就当成文字拼起来
func (m MiddlewareAccounts) fromFile(name string) string {
	return "`\"\"`${file:" + strings.TrimRight(m.Dir, "/") + "/" + name + "}"
}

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
			Endpoint: discoveredEndpoint, Password: m.fromFile(password), CollectionInterval: shortDuration(middlewareInterval),
			TLS: databaseTLS{Insecure: !a.TLS, InsecureSkipVerify: true}, Metrics: map[string]enabled{},
		}
		if a.Username != "" {
			one.Username = m.fromFile(username)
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
