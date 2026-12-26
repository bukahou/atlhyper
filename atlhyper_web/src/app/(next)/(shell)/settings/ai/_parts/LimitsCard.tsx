"use client";

/**
 * 「限制」：一次调查查多少、查一处等多久、谁能提问、一次动几个对象、日志里别人写的话怎么看、能自己动手的操作（白名单）。
 * 数值都由后端给（各自的出处在后端），这里只显示。
 */
import type { AIAutonomy, AutonomyRule } from "@/api/ai-autonomy";
import { useI18n } from "@/i18n/context";
import { inertNamespaces } from "@/lib/protected-namespace";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";

export function useRuleText() {
  const { t } = useI18n();
  const l = t.ui.ai.limits;
  const modal = t.ui.ai.allowlistModal;
  return (r: AutonomyRule, autonomy: AIAutonomy) => {
    const inert = inertNamespaces(r.namespaces, autonomy.protectedNamespaces);
    const note = autonomy.allowedChanges.includes(r.change) ? (inert.length ? ` · ${fill(modal.inert, { list: inert.join(t.ui.join.list) })}` : "") : modal.disallowed;
    return `${modal.changes[r.change]} · ${r.targetKinds.join(" / ")} · ${r.namespaces.length ? r.namespaces.join(t.ui.join.list) : l.allNamespaces}${note}`;
  };
}

export function LimitsCard({ autonomy, canWrite, onEditAllowlist }: { autonomy: AIAutonomy; canWrite: boolean; onEditAllowlist: () => void }) {
  const { t } = useI18n();
  const l = t.ui.ai.limits;
  const ruleText = useRuleText();
  const lim = autonomy.limits;
  const level = t.ui.levels.names[lim.chatMinLevel as 0 | 1 | 2 | 3];
  return (
    <Card title={l.title} aside={<span>{l.aside}</span>}>
      <div className="card-bd">
        <dl className="kv">
          <dt>{l.rounds}</dt>
          <dd>{fill(l.roundsValue, { rounds: lim.maxRounds, tools: lim.maxToolsPerRound })}</dd>
          <dt>{l.timeout}</dt>
          <dd>{fill(l.timeoutValue, { n: lim.toolTimeoutSeconds })}</dd>
          <dt>{l.parallel}</dt>
          <dd>{fill(l.parallelValue, { n: lim.maxAutoInvestigations })}</dd>
          <dt>{l.chat}</dt>
          <dd>{lim.chatMinLevel === 0 ? l.chatAll : fill(l.chatValue, { level })}</dd>
          <dt>{l.targets}</dt>
          <dd>{fill(l.targetsValue, { n: lim.maxTargetsPerRun, watch: lim.watchMinutes })}</dd>
          <dt>{l.outsideText}</dt>
          <dd>{l.outsideTextValue}</dd>
          <dt>{l.allowlist}</dt>
          <dd>
            <span className="row wrap">
              {autonomy.allowlist.length === 0 ? <span className="mut">{l.allowlistEmpty}</span> : autonomy.allowlist.map((r, i) => <span key={i} className={autonomy.allowedChanges.includes(r.change) ? undefined : "mut2"}>{ruleText(r, autonomy)}</span>)}
              {canWrite ? <Btn small onClick={onEditAllowlist}>{l.edit}</Btn> : <LockedAction need="ai.settings.write">{l.edit}</LockedAction>}
            </span>
          </dd>
        </dl>
      </div>
    </Card>
  );
}
