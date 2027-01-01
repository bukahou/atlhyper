package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/probe"
)

// query_probes 读外部探测（从集群外面访问对外域名）的结果，与探测页同一份（probes.Service）：最近几次、按格的次数与失败数。
// 打没打得开按这个域名的期望判、状态与连续失败几次都在探测模块里判，⛔ 这里不另算

// 时间范围：默认最近 1 小时，最短 5 分钟，最长 7 天（ClickHouse 只留 7 天）
const (
	probeDefaultSpan = time.Hour
	probeMinSpan     = 5 * time.Minute
	probeMaxSpan     = 7 * 24 * time.Hour
)

// ProbeReader 探测页的同一份数据（probes.Service 满足）
type ProbeReader interface {
	ProbeHost(ctx context.Context, clusterID, host string) (*model.ProbeHostEvidence, error)
	ProbeSeriesBetween(ctx context.Context, clusterID, host string, from, to time.Time, bucket time.Duration) (*model.ProbeSeries, error)
	ProbeHostKnown(ctx context.Context, clusterID, host string) (bool, error)
}

type queryProbesParams struct {
	Host  string `json:"host" jsonschema:"对外域名，如 example.com；写成带路径的网址也行，按其中的域名查（探测打的是这个域名配置的路径）"`
	Since string `json:"since,omitempty" jsonschema:"最近多久，如 30m、6h、24h、7d（不填为 1h）；与 start / end 只给一种"`
	Start string `json:"start,omitempty" jsonschema:"某一段时间的开始（RFC 3339，按用户的时区带偏移，如 2026-12-04T17:30:00+09:00）；与 end 成对给"`
	End   string `json:"end,omitempty" jsonschema:"某一段时间的结束（RFC 3339，带偏移）"`
}

func probeTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryProbesParams]{
		Name: "query_probes",
		Description: fmt.Sprintf("外部探测的结果，与探测页同一份：从集群外面定时访问一个对外域名（经公网入口），看打不打得开。"+
			"返回这个域名的探测配置（路径、期望、间隔、连续失败几次算打不开、多久里每次都打得开才算恢复、configured 有没有人填过）、现在的状态与连续失败几次、"+
			"（状态 unverified = 有应用回应、但不知道好不好：没人填过检查地址，默认打开的首页回 4xx，也从来没打开成功过。接口类服务的首页多半本来就回 404，"+
			"⛔ 不要当成打不开，也不要说它正常；要判断它好不好，得有人在 SLO 页给它填一个检查地址，如 /healthz；"+
			"状态 inside_blocked = 从集群里面连不上，从里面也从来没有过回应，或有人确认过从外面打得开：探测是从集群里面打的，路由器不支持绕回来时就是这样，"+
			"⛔ 不要说它从外面打不开）、"+
			"最近一次（状态码、没收到回应时的错误类别 dns / connect / tls / timeout / other、DNS / 连接 / TLS / 首字节各段耗时与总耗时，毫秒）、最近几次的结果、"+
			"收到回应的那几次是谁回的（responder：回应头 Server，回应里没有为空串；媒体类型；与这个域名正常时的媒体类型比 same / different / unknown——"+
			"网关自己回的错误页与应用回的一般不同；没记下时不给）、"+
			"这段时间的探测次数、失败次数、不知道好不好的次数（unverified，含 inside_blocked 时没连上的，不算失败、也不进成功比例）与成功比例，"+
			"以及按格的次数、失败数与状态（ok 都打得开 / partial 有失败 / down 全部失败 / unverified 没有失败但不知道好不好 / none 没有探测）。"+
			"时间可以是最近一段（since，默认 %s），也可以是某一段（start / end），最短 %s、最长 %s。"+
			"「从外面能不能打开」「用户那边是不是一半请求失败」看它。",
			spanMinutes(probeDefaultSpan), spanMinutes(probeMinSpan), spanText(probeMaxSpan)),
		Mentions:    []toolkit.Mention{{Tools: []string{"query_slo"}, Text: "入口自己记下的请求与 5xx 用 %s。"}},
		Permission:  toolkit.PermSLORead,
		Sensitivity: toolkit.S0Shape,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["since"].Pattern = errorsSincePattern
		},
		Refs: func(p queryProbesParams) []toolkit.Ref {
			if host, err := probeHostOf(p.Host); err == nil {
				return []toolkit.Ref{{Kind: toolkit.RefIngress, Name: host}}
			}
			return nil
		},
		Handler: func(ctx context.Context, clusterID string, p queryProbesParams) (string, error) {
			if d.Probes == nil {
				return "", errNotWired("外部探测")
			}
			return queryProbes(ctx, d.Probes, clusterID, p, time.Now())
		},
	})
}

// probeHostOf 给的域名或网址 → 小写的域名；带端口、不合格的不认（探测只打默认端口）
func probeHostOf(given string) (string, error) {
	raw := strings.TrimSpace(given)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Port() != "" || !probes.ValidHost(strings.ToLower(u.Hostname())) {
		return "", fmt.Errorf("%w：host 要是对外域名（如 example.com，不带端口），收到 %q", toolkit.ErrInvalidParams, given)
	}
	return strings.ToLower(u.Hostname()), nil
}

func queryProbes(ctx context.Context, r ProbeReader, clusterID string, p queryProbesParams, now time.Time) (string, error) {
	host, err := probeHostOf(p.Host)
	if err != nil {
		return "", err
	}
	from, to, err := absoluteOrSince(p.Since, p.Start, p.End, probeDefaultSpan, probeMaxSpan, now)
	if err != nil {
		return "", err
	}
	if to.Sub(from) < probeMinSpan {
		return "", fmt.Errorf("%w：时间范围最短 %s", toolkit.ErrInvalidParams, spanMinutes(probeMinSpan))
	}
	ev, err := r.ProbeHost(ctx, clusterID, host)
	if err != nil {
		return "", probeReadError(err)
	}
	if len(ev.Attempts) == 0 {
		known, err := r.ProbeHostKnown(ctx, clusterID, host)
		if err != nil {
			return "", fmt.Errorf("读探测配置失败: %w", err)
		}
		if !known {
			return "", fmt.Errorf("%w：这个集群没有对外域名 %s（不在路由里，也没有配置过探测）", toolkit.ErrNotFound, host)
		}
	}
	bucket := probes.SeriesBucketFor(to.Sub(from))
	series, err := r.ProbeSeriesBetween(ctx, clusterID, host, from, to, bucket)
	if err != nil {
		return "", probeReadError(err)
	}
	return marshal(probeResult(ev, series, from, to, bucket))
}

// probeReadError 探测模块的参数错误归到参数不合法；其余原样（Agent 查询失败带类别）
func probeReadError(err error) error {
	if errors.Is(err, probes.ErrInvalidParams) {
		return fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
	}
	return fmt.Errorf("读探测结果失败: %w", err)
}

type probeAttempt struct {
	At         string `json:"at"`
	OK         bool   `json:"ok"`
	Unverified bool   `json:"unverified,omitempty"` // 有回应但不知道好不好：不算打得开，也不算失败
	StatusCode int    `json:"statusCode"`
	ErrorType  string `json:"errorType,omitempty"`
	// Responder 收到回应时是谁回的；没收到回应或这次没记下回应头时不给
	Responder *model.ProbeResponder `json:"responder,omitempty"`
}

type probeLast struct {
	probeAttempt
	// Scheme https / http；http = 只开了 80 端口的入口，本来就没有证书
	Scheme   string       `json:"scheme"`
	PhasesMs probe.Phases `json:"phasesMs"`
	TotalMs  float64      `json:"totalMs"`
}

type probeWindow struct {
	From          string   `json:"from"`
	To            string   `json:"to"`
	BucketSeconds int      `json:"bucketSeconds"`
	Count         int64    `json:"count"`
	Failed        int64    `json:"failed"`
	Unverified    int64    `json:"unverified"`
	SuccessPct    *float64 `json:"successPct"` // 不算 Unverified；没有探测、或全都不知道好不好时为 null
}

type probeBucket struct {
	At     string `json:"at"`
	Count  int64  `json:"count"`
	Failed int64  `json:"failed"`
	// Unverified 不知道好不好的次数；没有时不给
	Unverified int64  `json:"unverified,omitempty"`
	State      string `json:"state"`
}

func probeResult(ev *model.ProbeHostEvidence, series *model.ProbeSeries, from, to time.Time, bucket time.Duration) map[string]any {
	recent := make([]probeAttempt, 0, len(ev.Attempts))
	for _, a := range ev.Attempts {
		recent = append(recent, probeAttempt{At: a.At, OK: a.OK, Unverified: a.Unverified, StatusCode: a.StatusCode, ErrorType: a.ErrorType, Responder: a.Responder})
	}
	var last *probeLast
	if ev.Last != nil {
		last = &probeLast{probeAttempt: probeAttempt{At: ev.Last.At, StatusCode: ev.Last.StatusCode, ErrorType: ev.Last.ErrorType}, Scheme: ev.Last.Scheme,
			PhasesMs: ev.Last.PhasesMs, TotalMs: ev.Last.TotalMs}
		if len(recent) > 0 {
			last.OK, last.Unverified, last.Responder = recent[0].OK, recent[0].Unverified, recent[0].Responder
		}
	}
	window := probeWindow{From: from.Format(time.RFC3339), To: to.Format(time.RFC3339), BucketSeconds: int(bucket / time.Second)}
	buckets := []probeBucket{}
	if series != nil {
		for _, pt := range series.Points {
			window.Count += pt.Count
			window.Failed += pt.Failed
			window.Unverified += pt.Unverified
			buckets = append(buckets, probeBucket{At: pt.At, Count: pt.Count, Failed: pt.Failed, Unverified: pt.Unverified,
				State: probes.PointState(pt.Count, pt.Failed, pt.Unverified)})
		}
	}
	if judged := window.Count - window.Unverified; judged > 0 {
		pct := math.Round(float64(judged-window.Failed)/float64(judged)*1000) / 10
		window.SuccessPct = &pct
	}
	t := ev.Criteria
	return map[string]any{
		"host": ev.Host, "path": t.Path, "expect": t.Expect, "intervalSeconds": t.IntervalSeconds, "failAfter": t.FailAfter,
		"configured": t.Configured, "recoverSeconds": model.ProbeRecoverSeconds,
		"state": ev.State, "consecutiveFailures": ev.ConsecutiveFailures,
		"last": last, "recent": recent, "cert": ev.Cert,
		"window": window, "buckets": buckets,
	}
}

// spanMinutes 不到一小时的时长写成「N 分钟」，否则同 spanText
func spanMinutes(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	return spanText(d)
}
