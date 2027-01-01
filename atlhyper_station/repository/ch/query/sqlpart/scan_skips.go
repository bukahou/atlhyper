package sqlpart

import "AtlHyper/common/logger"

// ScanSkips 一次查询里解析失败、被跳过的结果行。一行坏数据不让整次查询失败，
// 但必须留痕（数量 + 第一条原因）：否则列类型一变，数据就悄悄少了一截而没人知道
type ScanSkips struct {
	query string
	Count int
	first error
}

func NewScanSkips(query string) *ScanSkips { return &ScanSkips{query: query} }

func (s *ScanSkips) Add(err error) {
	if s.first == nil {
		s.first = err
	}
	s.Count++
}

// Report 有跳过的行时记一条告警；在查询函数里 defer 调用
func (s *ScanSkips) Report() {
	if s.Count > 0 {
		logger.Warn("ClickHouse 结果行解析失败，已跳过", "query", s.query, "rows", s.Count, "err", s.first)
	}
}
