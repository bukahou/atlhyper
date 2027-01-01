package operations

import (
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// longAgo 谁都没有刚确认过
type longAgo struct{}

func (longAgo) ConfirmedRecently(time.Time) bool { return false }

// 用外部账号登录的去自己的那一家确认。只开着一家时一定走得通：账号上记着的是以前的名字、升级时填的主机名、什么都没记，都去那一家；
// 开着几家而名字对不上时原样交回，由页面说没有这种登录方式，⛔ 不随便指一家
func TestRequire_GoesToTheirOwnProvider(t *testing.T) {
	one, two := []string{"google"}, []string{"google", "corp"}
	for _, c := range []struct {
		providers      []string
		recorded, want string
	}{
		{one, "google", "google"}, {one, "accounts.google.com", "google"}, {one, "sso", "google"}, {one, "", "google"},
		{two, "google", "google"}, {two, "corp", "corp"}, {two, "accounts.google.com", "accounts.google.com"}, {two, "", ""},
		{nil, "google", "google"},
	} {
		err := NewRecentIdentity(longAgo{}, c.providers...).Require(model.Operator{UserID: 1, Kind: database.UserKindSocial, Upstream: c.recorded})
		var need *model.ReauthRequired
		if !errors.As(err, &need) || need.Method != model.ReauthExternal || need.Provider != c.want {
			t.Errorf("开着 %q、账号上记着 %q：%+v，应去 %q", c.providers, c.recorded, need, c.want)
		}
	}
}
