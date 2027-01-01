package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// planReceipts 把晚到的回执补记进方案与事件时间线。两处会用到，都在各自的事务里、先写再读：
//   - 回执存进历史的那个事务：方案那时已有结论的补上（RecordResult）；
//   - 方案写结论的那个事务：判完到写下之间回执刚存进历史的补上（Conclude）。
//
// 要不要补、补什么由调用方给的规则定（database.PlanReceiptRule），这里只管读写。
// 两个事务谁先谁后都恰好由后一个看到、补一次
type planReceipts struct {
	plans     database.ActionPlanDialect
	commands  database.CommandDialect
	incidents database.AIOpsIncidentDialect
}

// noteOn 按规则核对方案现在的样子要不要补记这份回执；要就补一步、标待核实、写时间线
func (n planReceipts) noteOn(ctx context.Context, tx *sql.Tx, rule database.PlanReceiptRule, r database.PlanReceipt, at time.Time) error {
	if rule == nil {
		return nil
	}
	note, err := rule(r)
	if err != nil {
		return fmt.Errorf("核对方案 %s 要不要补记回执: %w", r.Plan.ID, err)
	}
	if note.Step.Code == "" {
		return nil
	}
	step := note.Step
	step.PlanID, step.At, step.CommandID = r.Plan.ID, at, r.CommandID
	q, args := n.plans.InsertStep(step)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("补记方案 %s 的回执: %w", r.Plan.ID, err)
	}
	if note.NeedsVerification != "" {
		q, args = n.plans.MarkNeedsVerification(r.Plan.ID, note.NeedsVerification)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("标方案 %s 待核实: %w", r.Plan.ID, err)
		}
	}
	if note.Timeline != nil {
		note.Timeline.Timestamp = at
	}
	return n.addTimeline(ctx, tx, note.Timeline)
}

// addTimeline 与方案同一个事务里写一条事件时间线；nil = 不挂在事件上
func (n planReceipts) addTimeline(ctx context.Context, tx *sql.Tx, entry *database.AIOpsIncidentTimeline) error {
	if entry == nil {
		return nil
	}
	q, args := n.incidents.InsertTimeline(entry)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("方案的一条写进事件时间线: %w", err)
	}
	return nil
}

// noteConcluded 方案刚写下结论（同一个事务里）：它下发过的指令，历史里已有成败、方案还不知道的补上
func (n planReceipts) noteConcluded(ctx context.Context, tx *sql.Tx, rule database.PlanReceiptRule, plan *database.ActionPlan, at time.Time) error {
	steps, err := n.steps(ctx, tx, plan.ID)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, st := range steps {
		if st.CommandID == "" || seen[st.CommandID] {
			continue
		}
		seen[st.CommandID] = true
		row, err := n.command(ctx, tx, st.CommandID)
		if err != nil {
			return err
		}
		if row == nil || (row.Status != command.StatusSuccess && row.Status != command.StatusFailed) {
			continue
		}
		r := database.PlanReceipt{Plan: plan, Steps: steps, CommandID: st.CommandID, Success: row.Status == command.StatusSuccess}
		if err := n.noteOn(ctx, tx, rule, r, at); err != nil {
			return err
		}
	}
	return nil
}

// planOf 步骤里记过这条指令的方案；没有时为 nil
func (n planReceipts) planOf(ctx context.Context, tx *sql.Tx, cmdID string) (*database.ActionPlan, error) {
	q, args := n.plans.SelectByCommand(cmdID)
	plan, err := n.plans.ScanPlan(tx.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return plan, err
}

func (n planReceipts) steps(ctx context.Context, tx *sql.Tx, planID string) ([]database.ActionPlanStep, error) {
	q, args := n.plans.SelectSteps(planID)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []database.ActionPlanStep
	for rows.Next() {
		st, err := n.plans.ScanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (n planReceipts) command(ctx context.Context, tx *sql.Tx, cmdID string) (*database.CommandHistory, error) {
	q, args := n.commands.SelectByCommandID(cmdID)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	return n.commands.ScanRow(rows)
}
