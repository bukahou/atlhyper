package portable

import (
	"database/sql"
	"strings"
	"testing"

	"AtlHyper/common/logger/loggertest"
)

// 时刻读不出来：留一条日志，写明是哪一行代码在读、读到什么；同一处只写一次。没有写过的（NULL、空串）不留
func TestStampColumns_UnreadableIsNoted(t *testing.T) {
	logs, _ := loggertest.CaptureExport(t)
	for range 3 {
		ParseStamp("2026-01-02 03:04")
	}
	ParseNullableStamp(sql.NullString{String: "2026-13-41T00:00:00Z", Valid: true})
	ParseStamp("")
	ParseNullableStamp(sql.NullString{})
	got := logs.Records()
	if len(got) != 2 || !strings.Contains(got[0].Attrs["err"], "2026-01-02 03:04") || !strings.Contains(got[1].Attrs["err"], "2026-13-41") {
		t.Fatalf("%+v", got)
	}
	for _, r := range got {
		if !strings.HasPrefix(r.Attrs["at"], "stamp_unreadable_test.go:") {
			t.Errorf("没写明是哪里在读：%v", r.Attrs)
		}
	}
}
