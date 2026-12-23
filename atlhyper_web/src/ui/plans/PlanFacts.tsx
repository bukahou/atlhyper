"use client";

/** 三件事分开说：指令执行没有（凭什么知道的）、指标达标没有、事件的恢复能不能算它的作用。都由后端按步骤判好，这里只翻成话；没执行过的不出 */
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";

export function PlanFacts({ facts }: { facts: ActionPlan["facts"] }) {
  const s = useI18n().t.ui.incidents.plans.facts;
  if (!facts.execution) return null;
  const rows = [
    { key: "execution", label: s.labels.execution, text: s.execution[facts.execution] },
    { key: "criteria", label: s.labels.criteria, text: facts.criteria && s.criteria[facts.criteria] },
    { key: "rollback", label: s.labels.rollback, text: facts.rollback && s.execution[facts.rollback] },
    { key: "recovery", label: s.labels.recovery, text: facts.recovery && s.recovery[facts.recovery] },
  ].filter((r) => r.text);
  return (
    <dl className="plan-facts">
      {rows.map((r) => (
        <div key={r.key}>
          <dt>{r.label}</dt>
          <dd>{r.text}</dd>
        </div>
      ))}
    </dl>
  );
}
