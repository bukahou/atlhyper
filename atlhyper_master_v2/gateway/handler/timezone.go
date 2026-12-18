package handler

import (
	"errors"
	"net/http"
	"time"
)

// maxTimeZoneName IANA 时区名的长度上限（最长的也不到 40 个字符）
const maxTimeZoneName = 64

// ErrBadTimeZone 不是 IANA 时区名
var ErrBadTimeZone = errors.New("时区要用 IANA 名，如 Asia/Tokyo")

// ParseTimeZone 看的人 / 提问人的时区：只认 IANA 名（UTC 也算）；Local（服务器本地）、偏移写法、找不到的一律拒绝
func ParseTimeZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > maxTimeZoneName {
		return nil, ErrBadTimeZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, ErrBadTimeZone
	}
	return loc, nil
}

// viewerZone 请求里 tz 参数给的看的人的时区；没给为 UTC，给了但不是 IANA 时区名时 ok = false
func viewerZone(r *http.Request) (loc *time.Location, ok bool) {
	tz := r.URL.Query().Get("tz")
	if tz == "" {
		return time.UTC, true
	}
	loc, err := ParseTimeZone(tz)
	return loc, err == nil
}
