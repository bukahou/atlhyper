package middleware

import (
	"testing"

	"github.com/expr-lang/expr"

	"AtlHyper/model_v3/cluster"
)

func ports(name string, number int32) []cluster.ContainerPort {
	return []cluster.ContainerPort{{Name: name, ContainerPort: number}}
}

// 官方镜像、Bitnami、各家 Operator 的、私有镜像站里转存的都认；名字只是开头一样的、出口程序、备份程序不认
var identifyCases = []struct {
	name  string
	image string
	ports []cluster.ContainerPort
	role  string // 空 = 不是
	port  int32
}{
	{"官方 Redis", "redis:8.0-alpine", ports("redis", 6379), RoleRedis, 6379},
	{"端口没有名字", "redis:7.0.15-alpine", ports("", 6379), RoleRedis, 6379},
	{"端口改过", "docker.io/library/redis:7", ports("redis", 7001), RoleRedis, 7001},
	{"没有声明端口", "redis:7", nil, RoleRedis, 0},
	{"哨兵用同一个镜像", "redis:8.0-alpine", ports("sentinel", 26379), RoleSentinel, 26379},
	{"Bitnami", "docker.io/bitnami/redis:7.2.4-debian-12-r9", ports("redis", 6379), RoleRedis, 6379},
	{"Bitnami 的哨兵", "docker.io/bitnami/redis-sentinel:7.2", ports("redis-sentinel", 26379), RoleSentinel, 26379},
	{"Operator 的", "quay.io/opstree/redis:v7.0.12", ports("redis-client", 6379), RoleRedis, 6379},
	{"Valkey", "valkey/valkey:8", ports("", 6379), RoleRedis, 6379},
	{"私有镜像站，写着端口与摘要", "registry.example.com:5000/mirror/redis@sha256:00ff", ports("", 6379), RoleRedis, 6379},
	{"出口程序", "oliver006/redis_exporter:v1.62", ports("metrics", 9121), "", 0},
	{"出口程序，另一种写法", "bitnami/redis-exporter:1", ports("metrics", 9121), "", 0},
	{"名字里带 redis 的应用", "example/redis-ui:1", ports("http", 8080), "", 0},
	{"TiDB", "pingcap/tidb:v8.5.3", append(ports("mysql-client", 4000), ports("status", 10080)...), RoleTiDB, 10080},
	{"PD", "pingcap/pd:v8.5.3", append(ports("client", 2379), ports("peer", 2380)...), RolePD, 2379},
	{"TiKV", "pingcap/tikv:v8.5.3", append(ports("client", 20160), ports("status", 20180)...), RoleTiKV, 20180},
	{"TiDB 的备份程序", "pingcap/tidb-backup-manager:v2.0.1", nil, "", 0},
	{"别人的 pd", "example/pd:1", ports("client", 2379), "", 0},
	{"PostgreSQL", "postgres:17", ports("", 5432), RolePostgreSQL, 5432},
	{"CloudNativePG", "ghcr.io/cloudnative-pg/postgresql:17.2", ports("postgresql", 5432), RolePostgreSQL, 5432},
	{"Zalando", "ghcr.io/zalando/spilo-17:4.0-p2", ports("", 5432), RolePostgreSQL, 5432},
	{"MySQL", "mysql:8.4", ports("mysql", 3306), RoleMySQL, 3306},
	{"MariaDB", "bitnami/mariadb:11", ports("mysql", 3306), RoleMySQL, 3306},
	{"应用", "example/checkout:1", ports("http", 8080), "", 0},
}

func TestIdentify(t *testing.T) {
	for _, tc := range identifyCases {
		rule, port, ok := Identify(tc.image, tc.ports)
		if ok != (tc.role != "") || rule.Role != tc.role || port != tc.port {
			t.Errorf("%s（%s）：认成 %q 端口 %d，要 %q 端口 %d", tc.name, tc.image, rule.Role, port, tc.role, tc.port)
		}
	}
}

func TestVersionOf(t *testing.T) {
	for image, want := range map[string]string{
		"redis:8.0-alpine": "8.0-alpine", "registry.example.com:5000/pingcap/tidb:v8.5.3": "v8.5.3",
		"registry.example.com:5000/redis": "", "redis@sha256:00ff": "", "redis:7@sha256:00ff": "7",
	} {
		if got := VersionOf(image); got != want {
			t.Errorf("%s 的版本是 %q，要 %q", image, got, want)
		}
	}
}

// 采集器按 Expression 挑端口，Station 按 Identify 认：同一张表两边要说得一样，不然认出来的收不到、收来的认不出
func TestExpression_SameAsIdentify(t *testing.T) {
	for _, role := range []string{RoleTiDB, RolePD, RoleTiKV, RoleRedis} {
		// 选项照采集器的（receiver/receivercreator/rules.go）：type 是变量，不是内置的函数
		program, err := expr.Compile(RuleOf(role).Expression(), expr.DisableBuiltin("type"))
		if err != nil {
			t.Fatalf("%s：%v", role, err)
		}
		hits := 0
		for _, tc := range identifyCases {
			for _, p := range tc.ports {
				got, err := expr.Run(program, map[string]any{"type": "port", "port": uint16(p.ContainerPort), "name": p.Name, "container_image": tc.image})
				if err != nil {
					t.Fatalf("%s（%s）：%v", tc.name, role, err)
				}
				if want := tc.role == role && p.ContainerPort == tc.port; got != want {
					t.Errorf("%s 的端口 %d：采集器按 %s 收 = %v，Station 认的是 %q", tc.name, p.ContainerPort, role, got, tc.role)
				} else if want {
					hits++
				}
			}
		}
		if hits == 0 {
			t.Errorf("%s 一个都没有对上", role)
		}
	}
}
