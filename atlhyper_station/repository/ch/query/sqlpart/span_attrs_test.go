package sqlpart

import (
	"testing"

	"AtlHyper/model/apm"
)

func TestSpanAttrExpr(t *testing.T) {
	got := SpanAttrExpr(apm.AttrHTTPMethod)
	want := "if(SpanAttributes['http.request.method'] != '', SpanAttributes['http.request.method'], SpanAttributes['http.method'])"
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if got := SpanAttrExpr(apm.AttrHTTPRoute); got != "SpanAttributes['http.route']" {
		t.Errorf("没有旧名字时直接取：%s", got)
	}
	if got := SQLString(`a'b\c`); got != `'a\'b\\c'` {
		t.Errorf("字面量转义：%s", got)
	}
}
