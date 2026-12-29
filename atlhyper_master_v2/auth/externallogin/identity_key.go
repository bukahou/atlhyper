package externallogin

import (
	"context"
	"strings"
	"time"
)

// identityKeyCheckTimeout 启动时核对身份键最多等这么久
const identityKeyCheckTimeout = 5 * time.Second

// warnAboutTrailingSlash 逐家核对：身份键在库里一个都没有，只差末尾一个斜杠的却有：多半是配置里多写或漏写了斜杠。
// 外部身份逐字节比较，这样以前的人再登录会成了第一次来的，而他的邮箱已经注册过、进不来，所以启动时提醒
func (m *ExternalLogin) warnAboutTrailingSlash() {
	ctx, cancel := context.WithTimeout(context.Background(), identityKeyCheckTimeout)
	defer cancel()
	for _, p := range m.cfg.Providers {
		m.warnIfOnlySlashDiffers(ctx, p)
	}
}

func (m *ExternalLogin) warnIfOnlySlashDiffers(ctx context.Context, p Provider) {
	key := p.IdentityKey
	other, had := strings.CutSuffix(key, "/")
	if !had {
		other = key + "/"
	}
	known, err := m.cfg.Accounts.HasIssuer(ctx, key)
	if err != nil || known {
		return // 读不出来时不拦着启动：真的登录时会再报
	}
	if similar, err := m.cfg.Accounts.HasIssuer(ctx, other); err == nil && similar {
		log.Warn("外部登录的签发方与以前的账号记着的只差末尾的斜杠：以前的人再登录会认不出来、进不来。请把它的身份键（MASTER_OIDC_<名>_IDENTITY_KEY；只有一家的写法是 MASTER_OIDC_IDENTITY_KEY）设成以前的那个",
			"provider", p.ID, "configured", key, "stored", other)
	}
}
