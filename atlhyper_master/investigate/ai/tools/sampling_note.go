package tools

import (
	"fmt"
	"strconv"

	"AtlHyper/atlhyper_master/shared/model"
)

// samplingNote 应用只送来一部分链路时写给模型的一句；全送的为空串
func samplingNote(s *model.TraceSampling) string {
	if s == nil {
		return ""
	}
	percent := strconv.FormatFloat(s.Percent, 'f', -1, 64)
	if s.Scaled {
		return fmt.Sprintf("它只送来约 %s%% 的链路：每秒请求数与次数已经按比例乘回去，是估计的，请求很少的接口会不准；错误率与延迟不受影响", percent)
	}
	return fmt.Sprintf("它只送来约 %s%% 的链路，链路里没写比例：每秒请求数与次数是收到的，真的约是它的 %s 倍；错误率与延迟不受影响", percent, strconv.FormatFloat(model.TimesOf(s.Percent), 'f', -1, 64))
}
