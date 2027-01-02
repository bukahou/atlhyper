package mysql

import (
	"database/sql"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// argument 一个说得过去的参数：切片给两个，文字给一个字，时刻给现在
func argument(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.Pointer:
		v := reflect.New(t.Elem())
		v.Elem().Set(argument(t.Elem()))
		return v
	case reflect.Slice:
		v := reflect.MakeSlice(t, 2, 2)
		for i := range 2 {
			v.Index(i).Set(argument(t.Elem()))
		}
		return v
	case reflect.String:
		return reflect.ValueOf("x").Convert(t)
	case reflect.Bool:
		return reflect.ValueOf(true).Convert(t)
	case reflect.Int, reflect.Int64:
		return reflect.ValueOf(1).Convert(t)
	case reflect.Struct:
		if t == reflect.TypeFor[time.Time]() {
			return reflect.ValueOf(time.Now())
		}
		v := reflect.New(t).Elem()
		for i := range t.NumField() {
			if t.Field(i).IsExported() {
				v.Field(i).Set(argument(t.Field(i).Type))
			}
		}
		return v
	}
	return reflect.Zero(t)
}

type statement struct {
	name, query string
	given       int // 给了几个参数；一个方法给几句的不知道各是几个，是 -1
}

var startsLikeSQL = regexp.MustCompile(`^\s*(SELECT|INSERT|UPDATE|DELETE|REPLACE|WITH)\b`)

// statementsIn 一个方法给回的里面有哪几句：一句带参数的，或几句（各自一个返回值，或一串）
func statementsIn(name string, results []reflect.Value) (out []statement) {
	given := -1
	if last := results[len(results)-1]; len(results) == 2 && last.Type() == reflect.TypeFor[[]any]() {
		given = last.Len()
	}
	for _, result := range results {
		var queries []string
		switch {
		case result.Kind() == reflect.String:
			queries = []string{result.String()}
		case result.Type() == reflect.TypeFor[[]string]():
			queries = result.Interface().([]string)
		}
		for _, query := range queries {
			if startsLikeSQL.MatchString(query) {
				out = append(out, statement{name, query, given})
			}
		}
	}
	return out
}

// givesStatements 这个方法给的是不是语句，看它给回什么；收接口、收一行结果的是拿来读的，不是
func givesStatements(method reflect.Type) bool {
	for i := range method.NumIn() {
		if in := method.In(i); in.Kind() == reflect.Interface || in == reflect.TypeFor[*sql.Rows]() {
			return false
		}
	}
	return method.NumOut() > 0 && (method.Out(0).Kind() == reflect.String || method.Out(0) == reflect.TypeFor[[]string]())
}

// writtenStatements 每个方法给的语句；自己执行的那几个（成员名单、账号邮件、报告里收 database.Queryer 的）不在内，由仓库层的测试跑
func writtenStatements() (out []statement) {
	dialect := reflect.ValueOf(NewDialect())
	tables := reflect.TypeFor[database.Dialect]()
	for i := range tables.NumMethod() {
		table := tables.Method(i)
		if table.Type.NumIn() != 0 || table.Type.NumOut() != 1 {
			continue
		}
		one := dialect.MethodByName(table.Name).Call(nil)[0]
		for j := range table.Type.Out(0).NumMethod() {
			name := table.Type.Out(0).Method(j).Name
			method := one.MethodByName(name)
			if !method.IsValid() || !givesStatements(method.Type()) {
				continue
			}
			var args []reflect.Value
			for k := range method.Type().NumIn() {
				args = append(args, argument(method.Type().In(k)))
			}
			call := method.Call
			if method.Type().IsVariadic() {
				call = method.CallSlice
			}
			out = append(out, statementsIn(table.Name+"."+name, call(args))...)
		}
	}
	return out
}

var quoted = regexp.MustCompile(`'[^']*'`)

func TestStatements_ArgumentCounts(t *testing.T) {
	all := writtenStatements()
	t.Logf("认出 %d 句", len(all))
	if len(all) < 420 {
		t.Errorf("只认出 %d 句，认方法的办法不对", len(all))
	}
	for _, s := range all {
		if wants := strings.Count(quoted.ReplaceAllString(s.query, ""), "?"); s.given >= 0 && wants != s.given {
			t.Errorf("%s: 语句里 %d 个参数，给了 %d 个\n%s", s.name, wants, s.given, strings.Join(strings.Fields(s.query), " "))
		}
	}
}

// 每个方法的语句都交给真的 MySQL 准备一遍：写法、表名、列名不对的在这里红。只准备，不执行
func TestStatements_PreparedByMySQL(t *testing.T) {
	_, db := openEmpty(t)
	if err := migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	all := writtenStatements()
	for _, s := range all {
		prepared, err := db.Prepare(s.query)
		if err != nil {
			t.Errorf("%s: %v\n%s", s.name, err, strings.Join(strings.Fields(s.query), " "))
			continue
		}
		_ = prepared.Close()
	}
	t.Logf("准备了 %d 句", len(all))
}
