package config

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/bukahou/akasha/pkg/idp/client"
	"github.com/bukahou/akasha/pkg/idp/federation"
)

// validate 打开了 MCP 入口时，成员在程序里填的地址、签发方都由 publicURL 算出：没填、不是 https 就启动失败
// （程序不会把令牌发给 http 的地址；只有本机可以用 http）
func (c MCPConfig) validate(publicURL string) error {
	if !c.Enabled {
		return nil
	}
	if err := checkSiteAddress(publicURL); err != nil {
		return fmt.Errorf("MASTER_PUBLIC_URL: 打开 MCP 入口（MASTER_MCP_ENABLED）时要填成员打开本系统的 https 地址，如 https://atlhyper.example.com: %w", err)
	}
	return nil
}

func checkSiteAddress(address string) error {
	if address == "" {
		return errors.New("现在没有填")
	}
	u, err := url.Parse(address)
	if err != nil || federation.CheckOrigin(address) != nil || u.User != nil {
		return errors.New("只写协议与域名，不带路径")
	}
	if u.Scheme != "https" && !client.IsLocalRedirect(address) {
		return errors.New("现在是 http，只有本机（localhost）可以")
	}
	return nil
}
