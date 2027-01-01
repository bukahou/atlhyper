package genai

import (
	"sort"
	"strconv"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// reasonOfErrorType error.type → 出错原因。error.type 是低基数的枚举值：AtlHyper 自己记的是 llm.ErrorKind，
// 别的服务按约定常记 HTTP 状态码或错误类名。只按枚举值与状态码区间归类，⛔ 不看错误文字（G1）
func reasonOfErrorType(t string) string {
	switch t {
	case "rate_limited", "rate_limit", "RateLimitError":
		return model.GenAIReasonRateLimited
	case "auth", "forbidden", "AuthenticationError", "PermissionDeniedError":
		return model.GenAIReasonAuth
	case "timeout", "deadline_exceeded", "APITimeoutError":
		return model.GenAIReasonTimeout
	case "provider_error", "InternalServerError":
		return model.GenAIReasonProviderError
	case "bad_request", "BadRequestError":
		return model.GenAIReasonBadRequest
	case "unreachable", "connection_lost", "incomplete", "APIConnectionError":
		return model.GenAIReasonNetwork
	case "refused":
		return model.GenAIReasonRefused
	case "canceled":
		return model.GenAIReasonCanceled
	case "unknown_tool", "permission_denied", "invalid_params", "tool_error":
		return model.GenAIReasonTool
	}
	if code, err := strconv.Atoi(t); err == nil {
		switch {
		case code == 429:
			return model.GenAIReasonRateLimited
		case code == 401 || code == 403:
			return model.GenAIReasonAuth
		case code == 408 || code == 504:
			return model.GenAIReasonTimeout
		case code >= 500:
			return model.GenAIReasonProviderError
		case code >= 400:
			return model.GenAIReasonBadRequest
		}
	}
	return model.GenAIReasonOther
}

// reasonOfFinish 停止原因里说明出了问题的那几种
func reasonOfFinish(f string) string {
	switch f {
	case apm.GenAIFinishLength, "max_tokens", "MAX_TOKENS":
		return model.GenAIReasonTruncated
	case apm.GenAIFinishContentFilter, "refusal", "SAFETY", "content_filtered", "guardrail_intervened":
		return model.GenAIReasonRefused
	}
	return ""
}

// callReasons 一次调用的出错原因（去重）：出错时按 error.type，没有 error.type 时为 other；
// 到了输出上限、被安全审核拦下即使没报错也算
func callReasons(failed bool, errorTypes, finishReasons []string) []string {
	seen := map[string]bool{}
	if failed {
		for _, t := range errorTypes {
			seen[reasonOfErrorType(t)] = true
		}
		if len(errorTypes) == 0 {
			seen[model.GenAIReasonOther] = true
		}
	}
	for _, f := range finishReasons {
		if r := reasonOfFinish(f); r != "" {
			seen[r] = true
		}
	}
	out := make([]string, 0, len(seen))
	for r := range seen {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// countReasons 次数多的在前，同样多按代码
func countReasons(counts map[string]int) []model.GenAIReasonCount {
	out := make([]model.GenAIReasonCount, 0, len(counts))
	for code, n := range counts {
		out = append(out, model.GenAIReasonCount{Code: code, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Code < out[j].Code
	})
	return out
}
