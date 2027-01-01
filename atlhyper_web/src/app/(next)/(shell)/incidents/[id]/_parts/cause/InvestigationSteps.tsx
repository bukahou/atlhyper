"use client";

/**
 * 调查过程：每步的工具、对象与结果摘要。交报告那一步另列交上去的改动与被退回的各处
 * （调查失败时，据此看每次交了什么、为什么没交上）。
 */
import type { IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { WithheldNote } from "@/ui/ask/WithheldNote";
import { EgressNote } from "@/ui/ask/EgressNote";
import { fill } from "@/lib/format/template";

type Step = IncidentInvestigation["steps"][number];

/** 交上去的改动与被退回的各处；都没有时不占位 */
function Submitted({ st }: { st: Step }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  if (st.changes.length === 0 && st.rejections.length === 0) return null;
  return (
    <div className="inv-submit">
      {st.changes.map((c) => (
        <div key={c.proposal}>
          <span className="xs mut2">{fill(s.submittedChange, { i: c.proposal })}</span>
          <br />
          <code>{c.change}</code>
        </div>
      ))}
      {st.rejections.length > 0 && <span className="xs mut2">{fill(s.rejections, { n: st.rejections.length })}</span>}
      {st.rejections.map((r, i) => (
        <div key={i} className="rej xs">
          <span className="mono">{r.field}</span>
          {r.detail}
        </div>
      ))}
    </div>
  );
}

/** 进行中与失败时展开（进行中已完成的几步会随刷新增加） */
export function InvestigationSteps({ steps, open }: { steps: Step[]; open?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  if (steps.length === 0) return null;
  return (
    <details className="inv-steps" open={open}>
      <summary>{fill(s.steps, { n: steps.length })}</summary>
      <ol>
        {steps.map((st, i) => (
          <li key={i}>
            <b>{t.ui.ask.tools[st.tool] ?? st.tool}</b>
            {st.target && <span className="mono"> · {st.target}</span>}
            {st.withheld ? (
              <WithheldNote withheld={st.withheld} lead=" · " />
            ) : (
              st.summary && (
                <details>
                  <summary className="xs mut2">{t.ui.ask.stepResult}</summary>
                  <span className="xs">{st.summary}</span>
                </details>
              )
            )}
            {(st.redacted > 0 || st.narrowed) && <EgressNote redacted={st.redacted} narrowed={st.narrowed} lead=" · " />}
            <Submitted st={st} />
          </li>
        ))}
      </ol>
    </details>
  );
}
