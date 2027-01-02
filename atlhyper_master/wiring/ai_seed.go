package wiring

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/vendors" // 登记各家模型厂商
	"AtlHyper/atlhyper_master/self/config"
)

// CheckAISeed 部署配置里给的第一个模型服务商是不是认得的一家、必须填的地址填了没有；没给时不查。
// 不认得的存进库也用不了，页面上还看不出是名字写错了，所以启动时就报
func CheckAISeed(seed config.AISeed) error {
	if seed.Provider == "" {
		return nil
	}
	if _, known := llm.VendorOf(seed.Provider); known {
		if llm.AddressMissing(seed.Provider, seed.BaseURL) {
			return fmt.Errorf("MASTER_AI_SEED_BASE_URL: %s 没有默认的地址，要填", seed.Provider)
		}
		return nil
	}
	var ids []string
	for _, v := range llm.Vendors() {
		ids = append(ids, v.ID)
	}
	return fmt.Errorf("MASTER_AI_SEED_PROVIDER: 不认得 %q，可选的是 %s", seed.Provider, strings.Join(ids, "、"))
}
