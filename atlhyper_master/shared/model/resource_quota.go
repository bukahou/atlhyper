// ResourceQuota Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// ResourceQuotaItem ResourceQuota 列表项
// QuotaUsage 配额的一项；Ratio 为已用 / 上限，读不懂时为 null
type QuotaUsage struct {
	Resource string   `json:"resource"`
	Used     string   `json:"used"`
	Hard     string   `json:"hard"`
	Ratio    *float64 `json:"ratio"`
	Tone     Tone     `json:"tone"` // 快满了 warn、满了 crit；其余与读不懂的为空串
}

type ResourceQuotaItem struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Scopes    []string          `json:"scopes,omitempty"`
	Hard      map[string]string `json:"hard,omitempty"`
	Used      map[string]string `json:"used,omitempty"`
	// Status 整体：ok / near_limit（有一项用到 90%）/ at_limit（有一项满了）/ unknown（读不懂）
	Status ViewStatus `json:"status"`
	// Usage 每一项的已用 / 上限与占比（占比高的在前）
	Usage     []QuotaUsage `json:"usage"`
	CreatedAt string       `json:"createdAt"`
	Age       string       `json:"age"`
}
