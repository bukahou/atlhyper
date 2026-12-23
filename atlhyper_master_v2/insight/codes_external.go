package insight

// 从外面探测的那一环（故障链的「外部」）：为什么说是它 / 为什么排除它，与证据里的几次探测。清单（Codes）在 codes.go
const (
	CodeWhyExternalOK   = "why.external_reachable" // {count}：这段时间从外面探测一直打得开，排除外部
	CodeWhyExternalNone = "why.external_no_data"   // {}：没有这个域名的探测结果
	// CodeWhyExternalUnverified {count}：这段时间都有回应，但有 count 次回 4xx、不知道好不好（没人填过检查地址）
	CodeWhyExternalUnverified = "why.external_unverified"
	// CodeWhyExternalFirst 外部一环 {leadSeconds}：外部探测比集群里最早出问题的一环（源头）早这么久先发现；外部是从外面看到的症状，不是链上的一环
	CodeWhyExternalFirst        = "why.external_first"
	CodeEvidenceProbeAttempts   = "evidence.probe_attempts"   // 外部：最近几次探测
	CodeEvidenceProbeWindow     = "evidence.probe_window"     // {count, failed}：故障链这段时间探测几次、几次没打开
	CodeEvidenceProbeOK         = "evidence.probe_ok"         // {status}
	CodeEvidenceProbeBadStatus  = "evidence.probe_bad_status" // {status}：收到了回应，但不算打得开
	CodeEvidenceProbeUnverified = "evidence.probe_unverified" // {status, path}：有回应，但没人填过检查地址，不知道好不好
	// CodeEvidenceProbeWindowUnverified {count, failed, unverified}：同 probe_window，其中有几次有回应但不知道好不好
	CodeEvidenceProbeWindowUnverified = "evidence.probe_window_unverified"
	CodeEvidenceProbeError            = "evidence.probe_error"  // {errorType}：dns / connect / tls / timeout / other
	CodeEvidenceProbeDNS              = "evidence.probe_dns"    // 外部：域名解析
	CodeEvidenceProbePhases           = "evidence.probe_phases" // 外部：最近一次的耗时分段
	// CodeEvidenceCertPlainHTTP {}：这个入口只开了 80 端口，按 http 打，本来就没有证书
	CodeEvidenceCertPlainHTTP = "evidence.cert_plain_http"
)
