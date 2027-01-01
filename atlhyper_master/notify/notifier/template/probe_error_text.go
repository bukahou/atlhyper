package template

import "AtlHyper/atlhyper_master/shared/wording"

// probeErrorText 外部探测最近一次失败：失败类别（probe.Error*）的说法，或状态码（收到了回应但不算打得开）
func probeErrorText(c *wording.Copy, code string) string {
	if code == "" {
		return ""
	}
	if text, ok := c.Message.ProbeErrors[code]; ok {
		return text
	}
	return wording.Fill(c.Message.StatusCode, "code", code)
}

// telemetryFirstLook 监控数据断了先去看哪里，按怎么断的（alert.TelemetryGap*）；认不出的按「没有新数据」
func telemetryFirstLook(c *wording.Copy, gap string) string {
	if text, ok := c.Message.TelemetryLook[gap]; ok {
		return text
	}
	return c.Message.TelemetryLook["no_data"]
}
