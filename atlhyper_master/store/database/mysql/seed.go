// seed.go 把种子数据写进库：只补缺的默认值，可重复执行。有哪些默认值见 store/database/seeddata。
// 第一个管理员要口令的规则，由 auth/localaccounts 建（主控启动时，迁移之后）。

package mysql

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database/portable"
	"AtlHyper/atlhyper_master/store/database/seeddata"
)

// fillSeeds 补齐种子数据
func fillSeeds(db *sql.DB) error {
	if err := initDefaultAIModels(db); err != nil {
		return err
	}
	return initDefaultRoleBudgets(db)
}

// initDefaultAIModels 初始化默认 AI 模型列表
// 逐行写，已有的（含用户改过的）原样不动：每次启动补齐缺失的内置模型。依赖 UNIQUE(provider, model)。
// ⛔ 不用 INSERT IGNORE：它把超长、类型不对的错误也一起咽掉
func initDefaultAIModels(db *sql.DB) error {
	now := portable.UTCStamp(time.Now())
	stmt, err := db.Prepare(`INSERT INTO ai_provider_models (provider, model, display_name, is_default, sort_order, context_window, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	added := 0
	for _, m := range seeddata.AIModels {
		_, err := stmt.Exec(m.Provider, m.Model, m.DisplayName, m.IsDefault, m.SortOrder, m.ContextWindow, now)
		if violatesUnique(err) {
			continue
		}
		if err != nil {
			log.Warn("插入默认模型失败", "provider", m.Provider, "model", m.Model, "err", err)
			continue
		}
		added++
	}

	if added > 0 {
		log.Info("已补齐内置 AI 模型", "added", added)
	}
	return nil
}

// initDefaultRoleBudgets 初始化默认角色预算（种子数据）
func initDefaultRoleBudgets(db *sql.DB) error {
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM ai_role_budget").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	now := portable.UTCStamp(time.Now())
	stmt, err := db.Prepare(`INSERT INTO ai_role_budget
		(role, daily_input_token_limit, daily_output_token_limit, daily_call_limit,
		 monthly_input_token_limit, monthly_output_token_limit, monthly_call_limit,
		 auto_trigger_min_severity, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, b := range seeddata.RoleBudgets {
		if _, err := stmt.Exec(b.Role,
			b.DailyInputTokenLimit, b.DailyOutputTokenLimit, b.DailyCallLimit,
			b.MonthlyInputTokenLimit, b.MonthlyOutputTokenLimit, b.MonthlyCallLimit,
			b.AutoTriggerMinSeverity, now); err != nil {
			log.Warn("插入默认角色预算失败", "role", b.Role, "err", err)
		}
	}

	log.Info("已初始化默认角色预算")
	return nil
}
