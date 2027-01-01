// ai_provider_input.go 核对填进来的服务地址。

package admin

import (
	"net/url"

	"AtlHyper/atlhyper_master/shared/model"
)

// baseURLProblem 接口地址哪里不合格；空串（用默认地址）与合格的返回空串
func baseURLProblem(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return model.ProblemFormat
	case u.User != nil:
		return model.ProblemHasCredentials // 地址会给能看设置的人看
	}
	return ""
}
