package admin

import (
	"slices"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/store/database"
)

// assignedProvider 持有某个用途的模型（预算列表里每行带上，前端不必再拼角色总览）
type assignedProvider struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

// roleHolders 用途 → 持有它的模型。一个用途同一时间只由一个模型持有；万一有多个，取列表里的第一个（与角色总览一致）
func roleHolders(providers []*database.AIProvider) map[string]*assignedProvider {
	holders := make(map[string]*assignedProvider)
	for _, p := range providers {
		for _, role := range p.Roles {
			if _, taken := holders[role]; !taken {
				holders[role] = &assignedProvider{ID: p.ID, Name: p.Name, Model: p.Model}
			}
		}
	}
	return holders
}

// budgetsInRoleOrder 按 ai.ValidRoles 的固定顺序排列；不认识的用途排在最后
func budgetsInRoleOrder(budgets []*database.AIRoleBudget) []*database.AIRoleBudget {
	rank := func(role string) int {
		if i := slices.Index(ai.ValidRoles, role); i >= 0 {
			return i
		}
		return len(ai.ValidRoles)
	}
	sorted := slices.Clone(budgets)
	slices.SortStableFunc(sorted, func(a, b *database.AIRoleBudget) int { return rank(a.Role) - rank(b.Role) })
	return sorted
}
