package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

// SchemaDraft 开发用：把 Go 类型按 encoding/json 的规则写成规格 components/schemas 的草稿（YAML 文本）。
//
// 命名的结构体各成一个 schema（名字 = prefix + 类型名），字段之间用 $ref 连；
// 指针为 nullable，切片为 array，map 为 object，time.Time 为 string。
// 枚举、说明写不出来（Go 类型里没有），贴进规格后人工补。不在运行时用。
func SchemaDraft(v any, prefix string) string {
	g := &schemaGen{prefix: prefix, done: map[string]bool{}, out: map[string]string{}}
	g.named(reflect.TypeOf(v))
	names := make([]string, 0, len(g.out))
	for n := range g.out {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(g.out[n])
	}
	return b.String()
}

type schemaGen struct {
	prefix string
	done   map[string]bool
	out    map[string]string
}

var (
	timeType = reflect.TypeOf(time.Time{})
	rawType  = reflect.TypeOf(json.RawMessage{})
)

func deref(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// named 命名结构体写成一个 schema，返回 $ref 名
func (g *schemaGen) named(t reflect.Type) string {
	t = deref(t)
	name := g.prefix + t.Name()
	if g.done[name] {
		return name
	}
	g.done[name] = true
	var b strings.Builder
	fmt.Fprintf(&b, "    %s:\n      type: object\n      additionalProperties: false\n", name)
	fields, required := g.fields(t)
	if len(required) > 0 {
		fmt.Fprintf(&b, "      required: [%s]\n", strings.Join(required, ", "))
	}
	b.WriteString("      properties:\n")
	for _, f := range fields {
		b.WriteString(f)
	}
	g.out[name] = b.String()
	return name
}

// fields 按 encoding/json：匿名嵌入的结构体展开；json:"-" 跳过；omitempty、omitzero 不算必填
func (g *schemaGen) fields(t reflect.Type) (props []string, required []string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && deref(f.Type).Kind() == reflect.Struct {
			p, r := g.fields(deref(f.Type))
			props, required = append(props, p...), append(required, r...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		ft := f.Type
		if strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") {
			// 这两种写法，指针为 nil 时整个字段不出现，不会是 null
			ft = deref(ft)
		} else {
			required = append(required, name)
		}
		props = append(props, fmt.Sprintf("        %s:\n%s", name, g.typeOf(ft, 10)))
	}
	return props, required
}

func (g *schemaGen) typeOf(t reflect.Type, indent int) string {
	pad := strings.Repeat(" ", indent)
	nullable := ""
	if t.Kind() == reflect.Pointer {
		nullable = pad + "nullable: true\n"
		t = deref(t)
	}
	switch {
	case t == timeType:
		return pad + "type: string\n" + nullable
	case t == rawType:
		return pad + "description: 任意 JSON\n" + nullable
	}
	switch t.Kind() {
	case reflect.Bool:
		return pad + "type: boolean\n" + nullable
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return pad + "type: integer\n" + nullable
	case reflect.Float32, reflect.Float64:
		return pad + "type: number\n" + nullable
	case reflect.String:
		return pad + "type: string\n" + nullable
	case reflect.Slice, reflect.Array:
		// 元素是指针时按非空写：JSON 数组里不会放 null
		return pad + "type: array\n" + nullable + pad + "items:\n" + g.typeOf(deref(t.Elem()), indent+2)
	case reflect.Map:
		return pad + "type: object\n" + nullable + pad + "additionalProperties:\n" + g.typeOf(t.Elem(), indent+2)
	case reflect.Struct:
		if t.Name() == "" {
			return pad + "type: object\n" + nullable
		}
		ref := g.named(t)
		if nullable != "" {
			return pad + "nullable: true\n" + pad + "allOf:\n" + pad + "- $ref: '#/components/schemas/" + ref + "'\n"
		}
		return pad + "$ref: '#/components/schemas/" + ref + "'\n"
	case reflect.Interface:
		return pad + "description: 任意值\n"
	}
	return pad + "description: " + t.String() + "\n"
}
