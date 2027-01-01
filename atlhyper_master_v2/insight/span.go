package insight

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// ParamSpan 结论句说的那段时间（秒）：页面上的模板写作 {span}，由前端按语言写成「7 天」「1 小时」
const ParamSpan = "span"

// withSpan 给标题句带上它说的那段时间
func withSpan(out *model.Insight, d time.Duration) *model.Insight {
	if out.Headline.Params == nil {
		out.Headline.Params = map[string]any{}
	}
	out.Headline.Params[ParamSpan] = int64(d / time.Second)
	return out
}

// windowSpan 这一页的数覆盖多长：网关按页面的时间窗现查过（windowed）就是那段时间，否则是快照覆盖的时间
func windowSpan(req Request, windowed bool, snapshot time.Duration) time.Duration {
	if windowed {
		return req.To.Sub(req.From)
	}
	return snapshot
}
