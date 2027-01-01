"use client";

/**
 * 一个用途的设置：用哪个模型、上限、什么时候自动运行、上限用完换成谁。
 * 模型分配与预算是两个接口：先改分配，再存预算；后一步失败时如实说「分配已改、上限没存上」。
 */
import type { AIAutonomy } from "@/api/ai-autonomy";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIProvider, RoleBudget } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { assignAIRoleMutation, updateAIBudgetMutation } from "@/queries/ai-settings";
import {
  AUTO_TRIGGER_MODES,
  AUTO_TRIGGER_SEVERITIES,
  budgetChangesFromDraft,
  budgetDraftFrom,
  budgetDraftProblems,
  roleAutoTrigger,
  type BudgetLimitField,
} from "@/lib/ai/ai-budget-form";
import { fill } from "@/lib/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { roleName } from "./role-text";

const LIMIT_ROWS: { period: "monthly" | "daily"; fields: [BudgetLimitField, BudgetLimitField, BudgetLimitField] }[] = [
  { period: "monthly", fields: ["monthlyInputTokenLimit", "monthlyOutputTokenLimit", "monthlyCallLimit"] },
  { period: "daily", fields: ["dailyInputTokenLimit", "dailyOutputTokenLimit", "dailyCallLimit"] },
];

export function BudgetModal({ budget, providers, autonomy, onClose }: { budget: RoleBudget; providers: AIProvider[]; autonomy?: AIAutonomy; onClose: () => void }) {
  const { t } = useI18n();
  const a = t.ui.ai;
  const m = a.budgetModal;
  const [draft, setDraft] = useState(() => budgetDraftFrom(budget));
  const [providerId, setProviderId] = useState<number | null>(budget.provider?.id ?? null);
  const [touched, setTouched] = useState(false);
  const [pending, setPending] = useState(false);
  const assign = useMutation(assignAIRoleMutation());
  const save = useMutation(updateAIBudgetMutation());
  const problems = budgetDraftProblems(draft, budget.role);
  const trigger = roleAutoTrigger(budget.role);
  const columnLabel = [m.inputTokens, m.outputTokens, m.calls];
  // 档位由触发方式与两个开关一起推出：改了触发方式、档位跟着变时写明（两个档位都是后端给的）
  const nextLevel = autonomy && trigger.mode ? (draft.autoTriggerMode === "manual" ? autonomy.levelWhenManual : autonomy.levelWhenAuto) : undefined;
  const levelChanges = autonomy !== undefined && nextLevel !== undefined && nextLevel !== autonomy.level;
  const levelName = (l: number) => a.autonomy.names[l as 0 | 1 | 2 | 3];

  const submit = async () => {
    setTouched(true);
    if (problems.length > 0) return;
    setPending(true);
    let assigned = false;
    try {
      if (providerId !== (budget.provider?.id ?? null)) {
        await assign.mutateAsync({ role: budget.role, providerId, providers });
        assigned = true;
      }
      await save.mutateAsync({ role: budget.role, changes: budgetChangesFromDraft(draft, budget.role) });
      toast(m.savedToast);
      onClose();
    } catch {
      toast(`${t.ui.common.failedPrefix}${assigned ? m.partial : t.aiSettingsPage.budgetSaveFailed}`);
    } finally {
      setPending(false);
    }
  };

  const problemText = problems.map((p) => (p === "scheduleIncomplete" ? m.problems.scheduleIncomplete : m.problems.limit));
  return (
    <Modal wide title={fill(m.title, { role: roleName(budget.role, a) })} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={levelChanges ? m.saveWithLevel : t.ui.common.save} pending={pending} />}>
      <Field label={m.model}>
        <select className="input" value={providerId ?? ""} onChange={(e) => setProviderId(e.target.value ? Number(e.target.value) : null)}>
          <option value="">{m.noModel}</option>
          {providers.map((p) => <option key={p.id} value={p.id}>{`${p.name} · ${p.model}`}</option>)}
        </select>
      </Field>
      {LIMIT_ROWS.map((row) => (
        <div className="field" key={row.period}>
          <span>{m[row.period]}</span>
          <div className="pform three">
            {row.fields.map((f, i) => (
              <Field key={f} label={columnLabel[i]}>
                <input className="input num" inputMode="numeric" value={draft.limits[f]} onChange={(e) => setDraft({ ...draft, limits: { ...draft.limits, [f]: e.target.value } })} />
              </Field>
            ))}
          </div>
        </div>
      ))}
      <p className="sm mut">{m.zeroUnlimited}</p>
      {trigger.severity && (
        <div className="field">
          <span>{m.trigger}</span>
          {trigger.mode && (
            <Seg label={m.mode} value={draft.autoTriggerMode} onChange={(autoTriggerMode) => setDraft({ ...draft, autoTriggerMode })} options={AUTO_TRIGGER_MODES.map((v) => ({ value: v, label: m.modes[v] }))} />
          )}
          {levelChanges && <p className="sm hot">{fill(m.levelChange, { from: levelName(autonomy.level), to: levelName(nextLevel) })}</p>}
          {trigger.mode && draft.autoTriggerMode === "schedule" && (
            <Field label={m.window} hint={m.windowHint}>
              <span className="row">
                <input className="input" type="time" value={draft.scheduleStartTime} onChange={(e) => setDraft({ ...draft, scheduleStartTime: e.target.value })} aria-label={`${m.window} 1`} />
                <span className="mut2">–</span>
                <input className="input" type="time" value={draft.scheduleEndTime} onChange={(e) => setDraft({ ...draft, scheduleEndTime: e.target.value })} aria-label={`${m.window} 2`} />
              </span>
            </Field>
          )}
          {!(trigger.mode && draft.autoTriggerMode === "manual") && (
            <Field label={m.minSeverity}>
              <Seg label={m.minSeverity} value={draft.autoTriggerMinSeverity} onChange={(autoTriggerMinSeverity) => setDraft({ ...draft, autoTriggerMinSeverity })} options={AUTO_TRIGGER_SEVERITIES.map((v) => ({ value: v, label: a.severity[v] }))} />
            </Field>
          )}
        </div>
      )}
      <Field label={m.fallback}>
        <select className="input" value={draft.fallbackProviderId ?? ""} onChange={(e) => setDraft({ ...draft, fallbackProviderId: e.target.value ? Number(e.target.value) : null })}>
          <option value="">{m.noFallback}</option>
          {providers.filter((p) => p.id !== providerId).map((p) => <option key={p.id} value={p.id}>{`${p.name} · ${p.model}`}</option>)}
        </select>
      </Field>
      {touched && problemText.length > 0 && <Note tone="crit">{[...new Set(problemText)].join(t.ui.join.clause)}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
