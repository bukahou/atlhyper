package atlhyper_master_v2

import (
	"hash/fnv"
	"reflect"
	"strings"
	"time"
	"unicode"
)

// sampler 按类型造一份填满的数据：每个列表一个元素、每个指针都有值，值由字段名推（同一个名字到处是同一个值，各处对得上），
// 推得不合适的在 set 里按「类型.字段」写明。用来核对读接口把每个字段都照原样送出来，不是像真的集群
type sampler struct {
	now time.Time
	set map[string]any
}

var sampleTimeType = reflect.TypeFor[time.Time]()

// sampleOf 一份 T，填满
func sampleOf[T any](s *sampler) T {
	var out T
	s.fill(reflect.ValueOf(&out).Elem(), "", "", 0)
	return out
}

// fill owner 是它所在的类型，field 是字段名
func (s *sampler) fill(v reflect.Value, owner, field string, depth int) {
	if value, ok := s.set[owner+"."+field]; ok {
		if value == nil {
			return
		}
		given := reflect.ValueOf(value)
		if v.Kind() == reflect.Pointer && given.Kind() != reflect.Pointer {
			v.Set(reflect.New(v.Type().Elem()))
			v = v.Elem()
		}
		v.Set(given.Convert(v.Type()))
		return
	}
	if depth > 12 {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		s.fill(v.Elem(), owner, field, depth)
	case reflect.Struct:
		if v.Type() == sampleTimeType {
			v.Set(reflect.ValueOf(s.at(field)))
			return
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				s.fill(v.Field(i), v.Type().Name(), f.Name, depth+1)
			}
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		s.fill(v.Index(0), owner, strings.TrimSuffix(field, "s"), depth+1)
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return
		}
		item := reflect.New(v.Type().Elem()).Elem()
		s.fill(item, owner, field+"Value", depth+1)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(reflect.ValueOf("app").Convert(v.Type().Key()), item)
	case reflect.String:
		v.SetString(s.text(owner, field))
	case reflect.Bool:
		v.SetBool(!strings.HasPrefix(field, "Not") && !strings.HasPrefix(field, "No") && !strings.HasSuffix(field, "Failed") && field != "Truncated")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(s.number(owner, field))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(s.number(owner, field)))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(s.number(owner, field)) + 0.5)
	}
}

// number 1 到 60，同一个名字到处一样；编号都是 1
func (s *sampler) number(_, field string) int64 {
	if field == "Status" || strings.HasSuffix(field, "ID") || strings.HasSuffix(field, "Id") {
		return 1
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(field))
	return int64(h.Sum32()%60) + 1
}

// at 之前的某一刻；结束、恢复比开始晚
func (s *sampler) at(field string) time.Time {
	for suffix, ago := range map[string]time.Duration{"StartedAt": 9 * time.Minute, "CreatedAt": 10 * time.Minute, "From": 12 * time.Minute, "StartsAt": 20 * time.Minute, "EndsAt": -time.Hour} {
		if strings.HasSuffix(field, suffix) {
			return s.now.Add(-ago)
		}
	}
	return s.now.Add(-5 * time.Minute)
}

// sampleNames 名字以这几个词结尾的字段写什么（先对上的算数）
var sampleNames = []struct{ suffix, value string }{
	{"ClusterID", "c1"}, {"ClusterId", "c1"}, {"IncidentID", "inc-1"}, {"PlanID", "plan-1"}, {"ConditionID", "cond-1"},
	{"MachineID", "m-1"}, {"CommandID", "cmd-1"}, {"ProfileID", "profile-1"},
	{"TraceID", "4bf92f3577b34da6a3ce929d0e0e4736"}, {"TraceId", "4bf92f3577b34da6a3ce929d0e0e4736"}, {"ParentSpanId", ""}, {"SpanID", "00f067aa0ba902b7"}, {"SpanId", "00f067aa0ba902b7"},
	{"Namespace", "shop"}, {"NodeName", "node-1"}, {"Node", "node-1"}, {"PodName", "checkout-7c9f8d6b5-x2x4z"}, {"Pod", "checkout-7c9f8d6b5-x2x4z"}, {"Container", "app"}, {"ContainerName", "app"},
	{"Environment", "prod"}, {"Env", "prod"}, {"EntityKey", "shop/pod/checkout-7c9f8d6b5-x2x4z"}, {"Subject", "shop/pod/checkout-7c9f8d6b5-x2x4z"}, {"RootCause", "shop/pod/checkout-7c9f8d6b5-x2x4z"},
	{"ServiceKey", "shop/checkout"}, {"Operation", "POST /orders"}, {"Domain", "shop.example.com"}, {"Host", "shop.example.com"}, {"URL", "https://example.com/page"}, {"Email", "alice@example.com"},
	{"Username", "alice"}, {"Actor", "alice"}, {"By", "alice"}, {"Severity", "critical"}, {"JSON", "{}"}, {"Image", "registry.example.com/shop/checkout:v2"}, {"IP", "203.0.113.7"}, {"Mount", "/"}, {"MountPoint", "/"}, {"Device", "/dev/sda1"},
}

func (s *sampler) text(owner, field string) string {
	for _, n := range sampleNames {
		if strings.HasSuffix(field, n.suffix) {
			return n.value
		}
	}
	for _, suffix := range []string{"At", "Time", "Timestamp", "Since", "Until", "From", "To"} {
		if strings.HasSuffix(field, suffix) {
			return s.at(field).UTC().Format(time.RFC3339)
		}
	}
	if field == "Name" || field == "Workload" || field == "Service" || field == "ServiceName" {
		for part, name := range map[string]string{"Pod": "checkout-7c9f8d6b5-x2x4z", "Node": "node-1", "Namespace": "shop", "Container": "app"} {
			if strings.HasPrefix(owner, part) {
				return name
			}
		}
		return "checkout"
	}
	if field == "Key" && strings.Contains(owner, "Entity") {
		return "shop/pod/checkout-7c9f8d6b5-x2x4z"
	}
	return lowerWords(field)
}

// lowerWords 字段名写成几个小写的词：FailureKind → failure kind
func lowerWords(field string) string {
	var b strings.Builder
	previous := ' '
	for _, c := range field {
		if unicode.IsUpper(c) && unicode.IsLower(previous) {
			b.WriteByte(' ')
		}
		b.WriteRune(unicode.ToLower(c))
		previous = c
	}
	return b.String()
}
