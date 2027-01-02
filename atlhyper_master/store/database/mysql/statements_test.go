package mysql

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// partly 还没写全、所以没接进 Dialect 的：写了的那几个照样准备；空的是一个都没写
var partly = map[string]any{"AIReport": &aiReportDialect{}, "Member": nil, "AccountMail": nil}

// argument 一个说得过去的参数：切片给两个，文字给一个字，时刻给现在
func argument(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.Pointer:
		v := reflect.New(t.Elem())
		if t.Elem().Kind() == reflect.Bool {
			v.Elem().SetBool(true)
		}
		return v
	case reflect.Slice:
		v := reflect.MakeSlice(t, 2, 2)
		for i := range 2 {
			v.Index(i).Set(argument(t.Elem()))
		}
		return v
	case reflect.String:
		return reflect.ValueOf("x").Convert(t)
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

// 每个方法的语句都交给真的 MySQL 准备一遍：写法、表名、列名、参数个数不对的在这里红。只准备，不执行
func TestStatements_PreparedByMySQL(t *testing.T) {
	_, db := openEmpty(t)
	if err := migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	dialect := reflect.ValueOf(NewDialect())
	prepared := 0
	tables := reflect.TypeFor[database.Dialect]()
	for i := range tables.NumMethod() {
		table := tables.Method(i)
		written, unfinished := partly[table.Name]
		if (unfinished && written == nil) || table.Type.NumIn() != 0 || table.Type.NumOut() != 1 {
			continue
		}
		one := reflect.ValueOf(written)
		if !unfinished {
			one = dialect.MethodByName(table.Name).Call(nil)[0]
		}
		for j := range table.Type.Out(0).NumMethod() {
			name := table.Type.Out(0).Method(j).Name
			method := one.MethodByName(name)
			if !method.IsValid() || method.Type().NumOut() != 2 || method.Type().Out(0).Kind() != reflect.String || method.Type().Out(1) != reflect.TypeFor[[]any]() {
				continue
			}
			var args []reflect.Value
			for k := range method.Type().NumIn() {
				args = append(args, argument(method.Type().In(k)))
			}
			out := method.Call(args)
			query, given := out[0].String(), out[1].Len()
			statement, err := db.Prepare(query)
			if err != nil {
				t.Errorf("%s.%s: %v\n%s", table.Name, name, err, strings.Join(strings.Fields(query), " "))
				continue
			}
			prepared++
			if wants := strings.Count(query, "?"); wants != given {
				t.Errorf("%s.%s: 语句里 %d 个参数，给了 %d 个", table.Name, name, wants, given)
			}
			_ = statement.Close()
		}
	}
	t.Logf("准备了 %d 句", prepared)
	if prepared < 400 {
		t.Errorf("只准备了 %d 句，认方法的办法不对", prepared)
	}
}
