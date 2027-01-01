// Package middlewareaccess 一套要只读账号才看得到自己的数的 PostgreSQL、MySQL、Redis 怎么给账号：建账号的语句、放进 Secret 的命令都写好；采集器不会自己重读账号的旧写法，再加一条重启的。
// 权限只给到收得到数为止；密码写占位，⛔ 不替人生成、不从页面收
package middlewareaccess

import (
	"regexp"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

// username 语句里建的那个只读账号叫什么
const username = "atlhyper"

// maxFieldManager K8s 只收这么长的 --field-manager
const maxFieldManager = 128

// safe 命令里只放这些字符的名字：K8s 自己的名字、Secret 的键都是这样，别的不往命令里写
var safe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Of 这一套怎么给账号；不要账号、账号已经好了的为 nil
func Of(src *middleware.System, report *middleware.Report) *model.MiddlewareAccess {
	if !report.Collecting || !slices.Contains([]string{middleware.KindPostgreSQL, middleware.KindMySQL, middleware.KindRedis}, src.Kind) {
		return nil
	}
	out := &model.MiddlewareAccess{Keys: []model.MiddlewareAccessKey{}, Placeholder: middleware.PlaceholderPassword, Steps: []model.MiddlewareAccessStep{}}
	onlyRestart, wants, mariaDB := true, false, false
	for i := range src.Instances {
		one := &src.Instances[i]
		if !lacks(src.Kind, one.State) {
			continue
		}
		wants, onlyRestart, mariaDB = true, onlyRestart && one.State == middleware.StateNeedsRestart, mariaDB || one.MariaDB
		key := model.MiddlewareAccessKey{Key: one.AccountKey, Problem: one.AccountProblem}
		if safe.MatchString(key.Key) && !slices.Contains(out.Keys, key) {
			out.Keys = append(out.Keys, key)
		}
	}
	if !wants {
		return nil
	}
	place := report.Accounts
	if place == nil {
		return out
	}
	out.Mounted = true
	if len(out.Keys) == 0 || !safe.MatchString(place.Namespace) || !safe.MatchString(place.Secret) || !safe.MatchString(place.Workload) {
		return out
	}
	if !onlyRestart {
		out.Steps = append(out.Steps, model.MiddlewareAccessStep{Code: model.MiddlewareAccessCreate, Text: createStatement(src.Kind, mariaDB)},
			model.MiddlewareAccessStep{Code: model.MiddlewareAccessPut, Text: putCommand(place, out.Keys)})
		var encrypted []string
		for _, k := range out.Keys {
			encrypted = append(encrypted, "--from-literal='"+k.Key+".tls=true'")
		}
		out.Encrypted = strings.Join(encrypted, " ")
	}
	if place.Reloads { // 采集器自己会重读，放好就有数
		return out
	}
	out.Steps = append(out.Steps, model.MiddlewareAccessStep{Code: model.MiddlewareAccessRestart, Text: "kubectl rollout restart statefulset/" + place.Workload + " -n " + place.Namespace})
	return out
}

// lacks 这个实例没有数是因为账号。Redis 不给看多半是保护模式，给了账号也没有用
func lacks(kind, state string) bool {
	switch state {
	case middleware.StateNeedsAccount, middleware.StateNeedsPassword, middleware.StateAccountRejected, middleware.StateAccountInvalid, middleware.StateNeedsRestart:
		return true
	case middleware.StateRefused:
		return kind != middleware.KindRedis
	}
	return false
}

func createStatement(kind string, mariaDB bool) string {
	switch kind {
	case middleware.KindPostgreSQL:
		return "CREATE USER " + username + " WITH PASSWORD '" + middleware.PlaceholderPassword + "';\n" +
			"GRANT pg_monitor TO " + username + ";"
	case middleware.KindRedis:
		return "ACL SETUSER " + username + " on '>" + middleware.PlaceholderPassword + "' resetkeys resetchannels -@all +info"
	}
	replication := "REPLICATION CLIENT"
	if mariaDB {
		replication = "REPLICA MONITOR"
	}
	return "CREATE USER '" + username + "'@'%' IDENTIFIED BY '" + middleware.PlaceholderPassword + "';\n" +
		"GRANT PROCESS, " + replication + " ON *.* TO '" + username + "'@'%';\n" +
		"GRANT SELECT ON performance_schema.* TO '" + username + "'@'%';"
}

// putCommand 各套用自己的 --field-manager：以后加第二套时，第一套的几项还在
func putCommand(place *middleware.AccountPlace, keys []model.MiddlewareAccessKey) string {
	lines := []string{"kubectl create secret generic " + place.Secret + " -n " + place.Namespace}
	for _, k := range keys {
		lines = append(lines, "--from-literal='"+k.Key+".username="+username+"'", "--from-literal='"+k.Key+".password="+middleware.PlaceholderPassword+"'")
	}
	manager := keys[0].Key
	lines = append(lines, "--dry-run=client -o yaml | kubectl apply --server-side --field-manager="+manager[:min(len(manager), maxFieldManager)]+" -f -")
	return strings.Join(lines, " \\\n  ")
}
