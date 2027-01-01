package tracesteps

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// maxStatementHead 语句只写头这么多个字
const maxStatementHead = 60

// textOf 一步做了什么：短的写在行上，完整的在详情里
func textOf(s *apm.Span) (short, full string) {
	full = s.OperationName()
	switch {
	case s.DB != nil:
		if s.DB.Statement != "" {
			full = s.DB.Statement
		}
		return databaseText(s), full
	case s.RPC != nil && s.RPC.Method != "":
		service := s.RPC.Service[strings.LastIndex(s.RPC.Service, ".")+1:]
		return strings.TrimPrefix(service+"/"+s.RPC.Method, "/"), full
	}
	return full, full
}

// databaseText 做什么、哪张表；没写表的写语句的头几个字
func databaseText(s *apm.Span) string {
	verb := strings.ToLower(s.DB.Operation)
	if verb != "" && s.DB.Table != "" {
		return verb + " " + s.DB.Table
	}
	if words := []rune(strings.Join(strings.Fields(s.DB.Statement), " ")); len(words) > 0 {
		if len(words) > maxStatementHead {
			return string(words[:maxStatementHead]) + "…"
		}
		return string(words)
	}
	if verb != "" {
		return verb
	}
	return s.OperationName()
}

// targetOf 数据库的种类与图标里的字，或外面的对方
func targetOf(s *apm.Span, kind string) (target, mark string) {
	switch {
	case kind == model.TraceStepDatabase:
		return s.DB.System, model.DatabaseMark(s.DB.System)
	case kind != model.TraceStepExternal || s.Peer == nil:
		return "", ""
	case s.Peer.Service != "":
		return s.Peer.Service, ""
	}
	return s.Peer.Address, ""
}
