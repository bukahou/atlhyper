// Package otlpbody 外面的机器送来的 OTLP 请求体：解开压缩、收拾文字。送来的一切都不可信，每一样都有上限。
package otlpbody

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// MaxUnpacked 一批解开之后最多多大：压缩包可以解出几千倍
const MaxUnpacked = 16 << 20

// ErrUnreadable 不是 OTLP，或大得离谱：再送也一样
var ErrUnreadable = errors.New("送来的一批读不懂")

// Unpack 解开压缩；encoding 为空是没有压缩
func Unpack(body []byte, encoding string) ([]byte, error) {
	if encoding == "" {
		if len(body) > MaxUnpacked {
			return nil, ErrUnreadable
		}
		return body, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, ErrUnreadable
	}
	defer zr.Close()
	raw, err := io.ReadAll(io.LimitReader(zr, MaxUnpacked+1))
	if err != nil || len(raw) > MaxUnpacked {
		return nil, ErrUnreadable
	}
	return raw, nil
}

// Tidy 合法的文字、最长 limit 字节，不从半个字中间断开
func Tidy(s string, limit int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}
