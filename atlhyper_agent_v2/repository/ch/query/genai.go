package query

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 调用大模型的链路查询。属性名只认 model_v3/apm 里登记的大模型约定（约定改名只改那里）。
//
// 「一次调用」= 同一条链路里同一个服务的段。用量只加问模型那几段（chat / text_completion /
// generate_content）：外层 invoke_agent 也可能带用量，加进来会重复计数（约定里专门提醒的坑）。

const (
	// defaultGenAICalls / maxGenAICalls 一次最多给几次调用（dev / prod 共用 ClickHouse，必须有上限；与指令的条数上限一致）
	defaultGenAICalls = 500
	maxGenAICalls     = command.MaxTraceLimit
	// maxGenAIDailyRows 每天每个用途一行，7 天 × 几十个用途足够
	maxGenAIDailyRows = 5000
	// maxGenAISpans 一次调用最多看几段
	maxGenAISpans = 500
	// maxGenAIContentChars 内容属性每项最多取多少个字符（按字符截，⛔ 按字节截会把中日文切坏）
	maxGenAIContentChars = 16 << 10
	// maxGenAIContentTotalBytes 一次调用的内容合计上限：经指令结果通道回传，超过后后面几段不带内容并标 contentTruncated
	maxGenAIContentTotalBytes = 4 << 20
	// genaiOuterSlack 外层按链路聚合时比内层的时间窗多看的长度：一次调用的段可能早于或晚于窗口边缘
	genaiOuterSlack = time.Hour
)

type genaiRepository struct {
	client sdk.ClickHouseClient
}

// NewGenAIQueryRepository 创建大模型调用查询仓库
func NewGenAIQueryRepository(client sdk.ClickHouseClient) repository.GenAIQueryRepository {
	return &genaiRepository{client: client}
}

// spanAttr SpanAttributes 里某个约定属性（键都是 apm 里登记的常量，不来自请求）
func spanAttr(key string) string { return "SpanAttributes['" + key + "']" }

// hasKey 属性里有没有这个键。与「取值不为空」一起写：单写后者时 ClickHouse 要读出每一行的整份属性才知道有没有，
// 先问键的话按跳数索引（mapKeys 的 bloom_filter）整块跳过没有这个键的数据
func hasKey(column, key string) string { return "mapContains(" + column + ", " + sqlString(key) + ")" }

// inferenceOpsSQL 问模型的操作列表（IN 里用）
func inferenceOpsSQL() string {
	quoted := make([]string, len(apm.GenAIInferenceOps))
	for i, op := range apm.GenAIInferenceOps {
		quoted[i] = "'" + op + "'"
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}

// genaiWindows 内层（找有大模型段的链路）与外层（按链路聚合）的时间条件。外层比内层宽 genaiOuterSlack
func genaiWindows(since time.Duration, start, end string) (inner []string, innerArgs []any, outer []string, outerArgs []any) {
	inner, innerArgs = traceTimeCondition("Timestamp", since, start, end)
	if start != "" && end != "" {
		if s, err := time.Parse(time.RFC3339Nano, start); err == nil {
			if e, err := time.Parse(time.RFC3339Nano, end); err == nil {
				return inner, innerArgs, []string{"Timestamp >= ?", "Timestamp <= ?"}, []any{s.Add(-genaiOuterSlack), e.Add(genaiOuterSlack)}
			}
		}
	}
	sec := sinceSeconds(since) + int64(genaiOuterSlack.Seconds())
	return inner, innerArgs, []string{fmt.Sprintf("Timestamp >= now() - INTERVAL %d SECOND", sec)}, nil
}

// buildGenAICallsQuery 每次调用一行。两段式：内层按时间窗与服务找出有大模型段的链路，
// 外层对这些链路里的全部段按（链路, 服务）聚合 —— 用途要取这个服务最早的那一段（可能不是大模型段）
func buildGenAICallsQuery(opts repository.GenAIQueryOptions) (string, []any) {
	inner, innerArgs, outer, outerArgs := genaiWindows(opts.Since, opts.StartTime, opts.EndTime)
	inner = append(inner, hasKey("SpanAttributes", apm.GenAIAttrOperationName), spanAttr(apm.GenAIAttrOperationName)+" != ''")
	if opts.Service != "" {
		inner = append(inner, "ServiceName = ?")
		innerArgs = append(innerArgs, opts.Service)
	}
	having, havingArgs := genaiUseHaving(opts)
	infer := "op IN " + inferenceOpsSQL()
	tokens := func(key string) string {
		return fmt.Sprintf("sumIf(toInt64OrZero(%s), %s)", spanAttr(key), infer)
	}
	q := fmt.Sprintf(`
		SELECT TraceId, ServiceName,
		       any(ns) AS namespace,
		       any(env) AS environment,
		       argMinIf(agent, Timestamp, op = '%[1]s') AS agentName,
		       argMin(SpanName, Timestamp) AS entrySpan,
		       if(countIf(op = '%[1]s') > 0, argMinIf(SpanId, Timestamp, op = '%[1]s'), argMinIf(SpanId, Timestamp, %[2]s)) AS callSpan,
		       min(Timestamp) AS startedAt,
		       (max(toUnixTimestamp64Nano(Timestamp) + toInt64(Duration)) - min(toUnixTimestamp64Nano(Timestamp))) / 1e6 AS durationMs,
		       sumIf(toInt64(Duration), %[2]s) / 1e6 AS waitingMs,
		       countIf(%[2]s) AS rounds,
		       countIf(op = '%[3]s') AS tools,
		       %[4]s AS tin, %[5]s AS tout, %[6]s AS tcr, %[7]s AS tcc, %[8]s AS trs,
		       groupUniqArrayIf(model, %[2]s AND model != '') AS models,
		       groupUniqArrayIf(errType, StatusCode = '%[9]s' AND op != '' AND op != '%[3]s' AND errType != '') AS errorTypes,
		       groupArrayIf(finish, %[2]s AND finish != '') AS finishRaw,
		       countIf(op = '%[1]s') AS agents,
		       countIf(op = '%[1]s' AND StatusCode = '%[9]s') AS agentsFailed,
		       argMaxIf(StatusCode, Timestamp, %[2]s) AS lastInferStatus,
		       countIf(op = '%[3]s' AND StatusCode = '%[9]s' AND errType IN (%[19]s)) AS toolReturned,
		       countIf(op = '%[3]s' AND StatusCode = '%[9]s' AND errType NOT IN (%[19]s)) AS toolErrors,
		       CAST(groupArrayIf(%[21]d)(tuple(if(tool = '', SpanName, tool), toInt64(Duration), if(StatusCode = '%[9]s', if(errType = '', '%[22]s', errType), ''), resultChars), op = '%[3]s') AS %[25]s) AS toolUses
		FROM (
			SELECT TraceId, ServiceName, SpanId, SpanName, Timestamp, Duration, StatusCode, SpanAttributes,
			       %[10]s AS op, %[11]s AS agent, %[12]s AS model, %[13]s AS errType, %[14]s AS finish,
			       %[15]s AS ns, %[20]s AS env, %[23]s AS tool, %[24]s AS resultChars
			FROM otel_traces
			WHERE TraceId IN (SELECT DISTINCT TraceId FROM otel_traces WHERE %[16]s)
			  AND %[17]s
		)
		GROUP BY TraceId, ServiceName
		HAVING %[18]s
		ORDER BY startedAt DESC`,
		apm.GenAIOpInvokeAgent, infer, apm.GenAIOpExecuteTool,
		tokens(apm.GenAIAttrInputTokens), tokens(apm.GenAIAttrOutputTokens),
		tokens(apm.GenAIAttrCacheReadInputTokens), tokens(apm.GenAIAttrCacheCreationInputTokens), tokens(apm.GenAIAttrReasoningOutputTokens),
		apm.StatusCodeError,
		spanAttr(apm.GenAIAttrOperationName), spanAttr(apm.GenAIAttrAgentName), spanAttr(apm.GenAIAttrRequestModel),
		spanAttr(apm.AttrErrorType), spanAttr(apm.GenAIAttrFinishReasons),
		serviceNamespaceExpr(""),
		strings.Join(inner, " AND "), strings.Join(outer, " AND "),
		strings.Join(having, " AND "),
		toolReturnedSQL(),
		envExpr(""),
		maxGenAISpans, apm.ErrorTypeOther, spanAttr(apm.GenAIAttrToolName), spanAttr(apm.AtlHyperAttrToolResultChars),
		toolUsesType,
	)
	args := append(append(innerArgs, outerArgs...), havingArgs...)
	return q, args
}

// toolReturnedSQL 退回给模型的那几种工具失败（apm.ToolReturnedErrorTypes）的 SQL 列表
func toolReturnedSQL() string {
	quoted := make([]string, len(apm.ToolReturnedErrorTypes))
	for i, t := range apm.ToolReturnedErrorTypes {
		quoted[i] = sqlString(t)
	}
	return strings.Join(quoted, ", ")
}

// genaiUseHaving 按链路聚合之后的条件：同一条链路里问过模型；给了时只要这个命名空间、这个环境、这种用途（与 Master 认用途的规则一致）
func genaiUseHaving(opts repository.GenAIQueryOptions) ([]string, []any) {
	having, args := []string{"rounds > 0"}, []any{}
	if opts.Namespace != "" {
		having, args = append(having, "namespace = ?"), append(args, opts.Namespace)
	}
	if opts.Env != nil {
		having, args = append(having, "environment = ?"), append(args, *opts.Env)
	}
	switch {
	case opts.Agent != "":
		having, args = append(having, "agentName = ?"), append(args, opts.Agent)
	case opts.Entry != "":
		having, args = append(having, "agentName = '' AND entrySpan = ?"), append(args, opts.Entry)
	}
	return having, args
}

// ListCalls 时间范围里的每次调用；多取一条用来判断有没有超出上限
func (r *genaiRepository) ListCalls(ctx context.Context, opts repository.GenAIQueryOptions) (*apm.GenAICallList, error) {
	limit := opts.Limit
	if limit <= 0 || limit > maxGenAICalls {
		limit = defaultGenAICalls
	}
	q, args := buildGenAICallsQuery(opts)
	rows, err := r.client.Query(ctx, q+fmt.Sprintf("\n\t\tLIMIT %d", limit+1), args...)
	if err != nil {
		return nil, fmt.Errorf("查大模型调用: %w", err)
	}
	defer rows.Close()
	out := &apm.GenAICallList{Calls: []apm.GenAICallRow{}}
	for rows.Next() {
		var c apm.GenAICallRow
		var rounds, tools, agents, agentsFailed, toolReturned, toolErrors uint64
		var lastInferStatus string
		var finishRaw []string
		var toolRaw [][]any
		if err := rows.Scan(&c.TraceID, &c.Service, &c.Namespace, &c.Environment, &c.Agent, &c.EntrySpan, &c.SpanID,
			&c.StartedAt, &c.DurationMs, &c.WaitingModelMs, &rounds, &tools,
			&c.Tokens.Input, &c.Tokens.Output, &c.Tokens.CacheRead, &c.Tokens.CacheCreation, &c.Tokens.Reasoning,
			&c.Models, &c.ErrorTypes, &finishRaw, &agents, &agentsFailed, &lastInferStatus, &toolReturned, &toolErrors, &toolRaw); err != nil {
			return nil, fmt.Errorf("读大模型调用: %w", err)
		}
		c.Rounds, c.Tools = int(rounds), int(tools)
		c.Failed = apm.CallFailed(int(agents), int(agentsFailed), lastInferStatus == apm.StatusCodeError)
		c.ToolReturned, c.ToolErrors = int(toolReturned), int(toolErrors)
		if c.ToolUses, err = toolUsesOf(toolRaw); err != nil {
			return nil, fmt.Errorf("读大模型调用里的工具: %w", err)
		}
		c.FinishReasons = parseFinishReasons(finishRaw)
		sort.Strings(c.Models)
		sort.Strings(c.ErrorTypes)
		if len(out.Calls) == limit {
			out.Truncated = true
			break
		}
		out.Calls = append(out.Calls, c)
	}
	return out, rows.Err()
}

// toolUsesType 每次工具那一列的类型：在查询里写明，驱动读出来的形状才不随服务端的设置变（段名是低基数类型、元组可能被自动起名）
const toolUsesType = "Array(Tuple(String, Int64, String, String))"

// toolUsesOf 一次调用里的每次工具（工具名、耗时纳秒、失败类别、结果字符数的文本）→ 按工具合起来（按第一次用到的先后）
func toolUsesOf(raw [][]any) ([]apm.GenAIToolUse, error) {
	out := []apm.GenAIToolUse{}
	index := map[string]int{}
	for _, r := range raw {
		if len(r) != 4 {
			return nil, fmt.Errorf("工具的一行有 %d 列", len(r))
		}
		name, ok1 := r[0].(string)
		durNs, ok2 := r[1].(int64)
		errType, ok3 := r[2].(string)
		chars, ok4 := r[3].(string)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return nil, fmt.Errorf("工具的一行类型不对：%T %T %T %T", r[0], r[1], r[2], r[3])
		}
		i, seen := index[name]
		if !seen {
			i = len(out)
			index[name] = i
			out = append(out, apm.GenAIToolUse{Name: name})
		}
		u := &out[i]
		u.DurationsMs = append(u.DurationsMs, float64(durNs)/1e6)
		if errType != "" {
			if u.Errors == nil {
				u.Errors = map[string]int{}
			}
			u.Errors[errType]++
		}
		if n, err := strconv.ParseInt(chars, 10, 64); err == nil {
			u.ResultChars += n
			u.Sized++
		}
	}
	return out, nil
}

// buildGenAIDailyQuery 每天每个用途的调用次数与 token：按 opts.TZ 的日历切天（空 = UTC），时区作为参数传
func buildGenAIDailyQuery(opts repository.GenAIQueryOptions) (string, []any) {
	calls, callArgs := buildGenAICallsQuery(opts)
	tz := opts.TZ
	if tz == "" {
		tz = "UTC"
	}
	q := fmt.Sprintf(`
		SELECT toDate(startedAt, ?) AS day, ServiceName, namespace, environment, agentName, if(agentName = '', entrySpan, '') AS entry,
		       count() AS calls, sum(tin + tout) AS tokens
		FROM (%s)
		GROUP BY day, ServiceName, namespace, environment, agentName, entry
		ORDER BY day
		LIMIT %d`, calls, maxGenAIDailyRows)
	return q, append([]any{tz}, callArgs...)
}

// DailyUsage 每天每个用途的调用次数与 token（按调用聚合后再按天汇总，与 ListCalls 同一个调用口径）；
// Day 是那个时区里的日期（以 UTC 零点的时刻表示）
func (r *genaiRepository) DailyUsage(ctx context.Context, opts repository.GenAIQueryOptions) ([]apm.GenAIDailyUsage, error) {
	q, args := buildGenAIDailyQuery(opts)
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查大模型每天的用量: %w", err)
	}
	defer rows.Close()
	out := []apm.GenAIDailyUsage{}
	for rows.Next() {
		var d apm.GenAIDailyUsage
		var calls uint64
		if err := rows.Scan(&d.Day, &d.Service, &d.Namespace, &d.Environment, &d.Agent, &d.EntrySpan, &calls, &d.Tokens); err != nil {
			return nil, fmt.Errorf("读大模型每天的用量: %w", err)
		}
		d.Calls = int(calls)
		d.Day = d.Day.UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// buildGenAICallSpansQuery 一次调用里这个服务的每一段
func buildGenAICallSpansQuery(withContent bool) string {
	content := "'', '', ''"
	if withContent {
		clip := func(key string) string {
			return fmt.Sprintf("substringUTF8(%s, 1, %d)", spanAttr(key), maxGenAIContentChars)
		}
		content = clip(apm.GenAIAttrInputMessages) + ", " + clip(apm.GenAIAttrOutputMessages) + ", " + clip(apm.GenAIAttrSystemInstructions)
	}
	return fmt.Sprintf(`
		SELECT SpanId, ParentSpanId, SpanName, Timestamp, toInt64(Duration), StatusCode,
		       %s, %s, if(%s != '', %s, %s), %s, %s,
		       toInt64OrZero(%s), toInt64OrZero(%s), toInt64OrZero(%s), toInt64OrZero(%s), toInt64OrZero(%s),
		       (%s != '' OR %s != '') AS hasContent,
		       %s,
		       %s AS ns,
		       %s AS env,
		       %s,
		       if(indexOf(Events.Name, '%s') > 0,
		          toUnixTimestamp64Nano(Events.Timestamp[indexOf(Events.Name, '%s')]) - toUnixTimestamp64Nano(Timestamp), -1) AS firstChunkNs
		FROM otel_traces
		WHERE TraceId = ? AND ServiceName = ? AND Timestamp >= ? AND Timestamp <= ?
		ORDER BY Timestamp
		LIMIT %d`,
		spanAttr(apm.GenAIAttrOperationName), spanAttr(apm.GenAIAttrAgentName),
		spanAttr(apm.GenAIAttrResponseModel), spanAttr(apm.GenAIAttrResponseModel), spanAttr(apm.GenAIAttrRequestModel),
		spanAttr(apm.GenAIAttrToolName), spanAttr(apm.AttrErrorType),
		spanAttr(apm.GenAIAttrInputTokens), spanAttr(apm.GenAIAttrOutputTokens), spanAttr(apm.GenAIAttrCacheReadInputTokens),
		spanAttr(apm.GenAIAttrCacheCreationInputTokens), spanAttr(apm.GenAIAttrReasoningOutputTokens),
		spanAttr(apm.GenAIAttrInputMessages), spanAttr(apm.GenAIAttrOutputMessages),
		content+", "+spanAttr(apm.GenAIAttrFinishReasons),
		serviceNamespaceExpr(""), envExpr(""),
		spanAttr(apm.AtlHyperAttrIncidentID), apm.AtlHyperEventFirstChunk, apm.AtlHyperEventFirstChunk,
		maxGenAISpans,
	)
}

// GetCall 一次调用的每一段（按开始时间）
func (r *genaiRepository) GetCall(ctx context.Context, traceID, service string, withContent bool) (*apm.GenAICallSpans, error) {
	if traceID == "" || service == "" {
		return nil, fmt.Errorf("traceID 与 service 必填")
	}
	from, to, err := traceWindow(ctx, r.client, traceID, time.Now())
	if err != nil {
		return nil, err
	}
	rows, err := r.client.Query(ctx, buildGenAICallSpansQuery(withContent), traceID, service, from, to)
	if err != nil {
		return nil, fmt.Errorf("查大模型调用的每一段: %w", err)
	}
	defer rows.Close()
	out := &apm.GenAICallSpans{TraceID: traceID, Service: service, Spans: []apm.GenAISpan{}}
	for rows.Next() {
		var s apm.GenAISpan
		var durNs int64
		var status, finishRaw string
		var hasContent bool
		var firstChunkNs int64
		if err := rows.Scan(&s.SpanID, &s.ParentSpanID, &s.Name, &s.StartedAt, &durNs, &status,
			&s.Operation, &s.Agent, &s.Model, &s.ToolName, &s.ErrorType,
			&s.Tokens.Input, &s.Tokens.Output, &s.Tokens.CacheRead, &s.Tokens.CacheCreation, &s.Tokens.Reasoning,
			&hasContent, &s.InputMessages, &s.OutputMessages, &s.SystemInstructions, &finishRaw, &out.Namespace, &out.Environment,
			&s.IncidentID, &firstChunkNs); err != nil {
			return nil, fmt.Errorf("读大模型调用的一段: %w", err)
		}
		if firstChunkNs >= 0 {
			ms := math.Round(float64(firstChunkNs)/1e5) / 10
			s.FirstChunkMs = &ms
		}
		s.DurationMs = float64(durNs) / 1e6
		s.Failed = status == apm.StatusCodeError
		s.FinishReasons = parseFinishReasons([]string{finishRaw})
		out.ContentCaptured = out.ContentCaptured || hasContent
		out.Spans = append(out.Spans, s)
	}
	capGenAIContent(out, maxGenAIContentTotalBytes)
	return out, rows.Err()
}

// capGenAIContent 按先后累计内容的字节数，超过 limit 的段不带内容并标 ContentTruncated
func capGenAIContent(out *apm.GenAICallSpans, limit int) {
	total := 0
	for i := range out.Spans {
		s := &out.Spans[i]
		n := len(s.InputMessages) + len(s.OutputMessages) + len(s.SystemInstructions)
		if n == 0 {
			continue
		}
		if total+n > limit {
			s.InputMessages, s.OutputMessages, s.SystemInstructions = "", "", ""
			out.ContentTruncated = true
			continue
		}
		total += n
	}
}

// parseFinishReasons 停止原因的属性是字符串数组：ClickHouse 里存成 JSON 数组文本（"[\"stop\"]"），
// 也有 SDK 写成单个字符串。按结构解析，解析不了的原样当一个值；去重、排序
func parseFinishReasons(raw []string) []string {
	seen := map[string]bool{}
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		var list []string
		if strings.HasPrefix(r, "[") && json.Unmarshal([]byte(r), &list) == nil {
			for _, v := range list {
				if v != "" {
					seen[v] = true
				}
			}
			continue
		}
		seen[r] = true
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
