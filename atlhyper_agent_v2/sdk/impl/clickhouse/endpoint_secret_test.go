package clickhouse

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// 地址里带着密码：密码里有要转义的字符时地址解析不了，出错的说明会进日志，不能把密码一起带出去
func TestNewClient_ErrorsHidePassword(t *testing.T) {
	parsable := map[string]bool{"placeholder": true, "placeholder%2Fx": true, "placeholder@x": true, "placeholder:x": true}
	passwords := slices.Collect(maps.Keys(parsable))
	for _, password := range append(passwords, "placeholder%zz", "placeholder/x", "placeholder#x", "placeholder?x", "placeholder x", "placeholder[x", "placeholder\\x") {
		t.Run(password, func(t *testing.T) {
			client, err := NewClient("clickhouse://default:"+password+"@127.0.0.1:1", "atlhyper", time.Second, 0)
			if err == nil {
				_, err = client.Query(context.Background(), "SELECT 1")
				_ = client.Close()
			}
			if err == nil {
				t.Fatal("应当出错：解析不了，或者连不上")
			}
			if strings.Contains(err.Error(), "placeholder") {
				t.Errorf("出错的说明带着密码：%v", err)
			}
			if errors.Is(err, errAddressUnparsable) == parsable[password] {
				t.Errorf("解析得了的应当是连不上，解析不了的应当写明怎么改：%v", err)
			}
		})
	}
}
