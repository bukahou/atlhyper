package metrics

import "slices"

// HasRates 这一类里靠两次采样算出来的读数有没有：没查到、还没有两次采样时没有
func (m *NodeMetrics) HasRates(section string) bool {
	return !slices.Contains(m.Unavailable, section) && !slices.Contains(m.Pending, section)
}
