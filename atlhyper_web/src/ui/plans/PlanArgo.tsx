"use client";

/**
 * 方案改的对象归 Argo CD 管时怎么处理（后端按同步策略判好）：开了自动同步或自动纠偏的拦下、给出 git 里该改的字段；
 * 都没开的照常执行、提示下次同步会改回；读不到策略的提醒。重启不改清单，不显示。
 */
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { argoLead } from "./argo-text";

type Argo = NonNullable<ActionPlan["argo"]>;

export function PlanArgo({ argo }: { argo: Argo }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans.argo;
  const lead = argoLead(argo, s);
  if (!lead) return null;
  return (
    <div className={`plan-argo stack${argo.blocked ? " crit" : ""}`}>
      <p className="xs">{lead}</p>
      {argo.gitEdits.length > 0 && (argo.blocked || argo.reverted) && (
        <>
          <p className="xs mut2">{argo.path ? fill(s.whereRepo, { repo: argo.repoUrl, path: argo.path }) : s.where}</p>
          <ul className="xs mono">
            {argo.gitEdits.map((e) => (
              <li key={e.field}>
                {e.field}: {e.value}
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
