package log

import (
	"math"
	"strconv"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
)

// Request 一条日志说的是哪次请求：方法、路径、状态码、用了多久，都取自字段；没有写的为空（状态码、耗时为 null）
type Request struct {
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Status     *int     `json:"status"`
	Failed     bool     `json:"failed"` // 状态码是 5xx
	DurationMs *float64 `json:"durationMs"`
}

// 字段的名字只在这里写一份：OpenTelemetry 的标准名（新、旧）在前，之后是各语言日志库里常见的写法。⛔ 不看正文、不认某个应用自己的写法
var (
	methodFields = append(apm.AttrHTTPMethod.Names(), "method", "http_method", "request_method")
	pathFields   = append(append(apm.AttrHTTPRoute.Names(), apm.AttrURLPath.Names()...), "path", "http_path", "request_path", "uri", "route")
	statusFields = append(apm.AttrHTTPStatus.Names(), "status", "status_code", "statusCode", "http_status", "response_status")
	// durationFields 名字里带着单位的，值是数字；值是「1 个单位」合多少毫秒
	durationFields = []struct {
		name string
		ms   float64
	}{
		{"http.server.request.duration", 1000}, {"http.client.request.duration", 1000}, {"http.server.duration", 1},
		{"duration_ms", 1}, {"durationMs", 1}, {"latency_ms", 1}, {"latencyMs", 1}, {"elapsed_ms", 1}, {"response_time_ms", 1}, {"duration_seconds", 1000},
	}
	// spokenDurationFields 名字里没有单位的：值自己带着单位（如 12.5ms、1.2s）才认，光一个数说不出是毫秒还是秒
	spokenDurationFields = []string{"duration", "latency", "elapsed", "response_time"}
)

// RequestOf 从字段里认出这条日志说的是哪次请求；方法、状态码、耗时一样都没有时为 nil（光有路径的多半不是请求）
func RequestOf(attributes map[string]string) *Request {
	if len(attributes) == 0 {
		return nil
	}
	r := &Request{Method: methodOf(attributes), Status: statusOf(attributes), DurationMs: durationOf(attributes)}
	if r.Method == "" && r.Status == nil && r.DurationMs == nil {
		return nil
	}
	r.Path, _, _ = strings.Cut(firstOf(attributes, pathFields), apm.URLQuerySep)
	r.Failed = r.Status != nil && *r.Status >= 500
	return r
}

func firstOf(attributes map[string]string, names []string) string {
	for _, n := range names {
		if v := strings.TrimSpace(attributes[n]); v != "" {
			return v
		}
	}
	return ""
}

var httpMethods = map[string]bool{"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "OPTIONS": true, "CONNECT": true, "TRACE": true, "QUERY": true}

// methodOf 「method」在远程调用的日志里也常用来写方法名：只认 HTTP 的那几个
func methodOf(attributes map[string]string) string {
	for _, n := range methodFields {
		if v := strings.ToUpper(strings.TrimSpace(attributes[n])); httpMethods[v] {
			return v
		}
	}
	return ""
}

// statusOf 三位数的才是状态码：「status」也常用来写 ok、running 这类
func statusOf(attributes map[string]string) *int {
	for _, n := range statusFields {
		if v, err := strconv.Atoi(strings.TrimSpace(attributes[n])); err == nil && v >= 100 && v <= 599 {
			return &v
		}
	}
	return nil
}

func durationOf(attributes map[string]string) *float64 {
	valid := func(ms float64) *float64 {
		if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
			return nil
		}
		rounded := apm.RoundTo(ms, 3)
		return &rounded
	}
	for _, f := range durationFields {
		if v, err := strconv.ParseFloat(strings.TrimSpace(attributes[f.name]), 64); err == nil {
			return valid(v * f.ms)
		}
	}
	for _, n := range spokenDurationFields {
		raw := strings.TrimSpace(attributes[n])
		if _, err := strconv.ParseFloat(raw, 64); raw == "" || err == nil {
			continue
		}
		if d, err := time.ParseDuration(strings.ReplaceAll(raw, " ", "")); err == nil {
			return valid(float64(d) / float64(time.Millisecond))
		}
	}
	return nil
}
