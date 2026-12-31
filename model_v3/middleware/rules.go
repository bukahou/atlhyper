package middleware

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Port 容器声明的一个端口
type Port struct {
	Name   string
	Number int32
}

// Rule 一种实例怎么认：什么镜像、在哪个端口上报自己的状态。
//
// Station 按它从 Pod 里认（Identify），采集器自动认的规则由它生成（Expression）：两边只有这一处。
// ⛔ 只认各家公布的镜像名，不认某个应用自己起的名字。
type Rule struct {
	Kind string
	Role string
	// image 仓库名的正则，对最后一段或最后两段。前面的镜像站与路径不管：私有镜像站里转存的也认
	image string
	// 端口照容器声明的认：号码对得上，或名字是其中一个
	port      int32
	portNames []string
}

var (
	redisImages    = `redis|redis-cluster|redis-stack|redis-stack-server|valkey|valkey-cluster`
	sentinelImages = `redis-sentinel|valkey-sentinel`

	// rules 同一种镜像有几条时先写的优先
	rules = []Rule{
		{Kind: KindTiDB, Role: RoleTiDB, image: `tidb|tidb-enterprise`, port: 10080, portNames: []string{"status"}},
		{Kind: KindTiDB, Role: RolePD, image: `pingcap/pd|pingcap/pd-enterprise`, port: 2379, portNames: []string{"client"}},
		{Kind: KindTiDB, Role: RoleTiKV, image: `tikv|tikv-enterprise`, port: 20180, portNames: []string{"status"}},
		{Kind: KindRedis, Role: RoleRedis, image: redisImages, port: 6379, portNames: []string{"redis", "tcp-redis"}},
		// 哨兵多半与 Redis 用同一个镜像，只看得出端口不一样
		{Kind: KindRedis, Role: RoleSentinel, image: sentinelImages + "|" + redisImages, port: 26379, portNames: []string{"sentinel", "tcp-sentinel"}},
		{Kind: KindPostgreSQL, Role: RolePostgreSQL, port: 5432, portNames: []string{"postgres", "postgresql", "tcp-postgresql"},
			image: `postgres|postgresql|postgresql-repmgr|postgis|timescaledb|timescaledb-ha|pgvector|spilo-[0-9]+|crunchy-postgres`},
		{Kind: KindMySQL, Role: RoleMySQL, port: 3306, portNames: []string{"mysql"},
			image: `mysql|mysql-server|community-server|mariadb|mariadb-galera|percona|percona-server|percona-xtradb-cluster`},
	}
)

// RuleOf 某个角色的那一条
func RuleOf(role string) Rule {
	return rules[slices.IndexFunc(rules, func(r Rule) bool { return r.Role == role })]
}

// imagePattern 整个镜像地址对不对得上：名字要是完整的一段，后面只能是版本或摘要。
// tidb-backup-manager、redis-exporter 这样只是开头一样的不算
func (r Rule) imagePattern() string { return `(^|/)(` + r.image + `)([:@]|$)` }

// Expression 采集器 receiver_creator 的规则：这种镜像的容器声明了的、对得上的那个端口
func (r Rule) Expression() string {
	return fmt.Sprintf(`type == "port" && container_image matches %q && (port == %d || name in ["%s"])`,
		r.imagePattern(), r.port, strings.Join(r.portNames, `", "`))
}

func (r Rule) portIn(ports []Port) (int32, bool) {
	for _, p := range ports {
		if p.Number == r.port || slices.Contains(r.portNames, p.Name) {
			return p.Number, true
		}
	}
	return 0, false
}

// Identify 这个容器是哪一种，与它在哪个端口上；不是中间件时 ok 为假，没有声明端口时 port 为 0
func Identify(image string, ports []Port) (rule Rule, port int32, ok bool) {
	for i, r := range rules {
		if !imagePatterns[i].MatchString(image) {
			continue
		}
		if p, found := r.portIn(ports); found {
			return r, p, true
		}
		if !ok {
			rule, ok = r, true
		}
	}
	return rule, 0, ok
}

var imagePatterns = func() (out []*regexp.Regexp) {
	for _, r := range rules {
		out = append(out, regexp.MustCompile(r.imagePattern()))
	}
	return out
}()

var mariaDBImages = regexp.MustCompile(`(^|/)mariadb(-galera)?([:@]|$)`)

// IsMariaDB 镜像是不是 MariaDB 的
func IsMariaDB(image string) bool { return mariaDBImages.MatchString(image) }

// VersionOf 镜像的版本：v8.5.3、8.0-alpine；只写了摘要的没有
func VersionOf(image string) string {
	name, _, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], "@")
	_, tag, _ := strings.Cut(name, ":")
	return tag
}
