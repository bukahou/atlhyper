// Package envkeys 把读环境变量时的错误换成写着变量名的：解析库只给 Go 的字段名，看的人不知道该改哪个变量。
package envkeys

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/caarlos0/env/v11"
)

// Named 把 err 里的字段名换成 config（配置结构体，值不用）里那个字段的环境变量名；别的错误原样
func Named(err error, config any) error {
	var agg env.AggregateError
	if !errors.As(err, &agg) {
		return err
	}
	keys := map[string][]string{}
	collect(reflect.TypeOf(config), keys)
	out := make([]error, 0, len(agg.Errors))
	for _, e := range agg.Errors {
		var pe env.ParseError
		if errors.As(e, &pe) && len(keys[pe.Name]) > 0 {
			out = append(out, fmt.Errorf("%s: 格式不对: %w", strings.Join(keys[pe.Name], " / "), pe.Err))
			continue
		}
		out = append(out, e)
	}
	return errors.Join(out...)
}

// collect 字段名 → 环境变量名；没写环境变量名的结构体往里找。几层里有同名字段时都列出来
func collect(t reflect.Type, out map[string][]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		key, _, _ := strings.Cut(f.Tag.Get("env"), ",")
		switch {
		case key != "":
			out[f.Name] = append(out[f.Name], key)
		case f.Type.Kind() == reflect.Struct:
			collect(f.Type, out)
		}
	}
}
