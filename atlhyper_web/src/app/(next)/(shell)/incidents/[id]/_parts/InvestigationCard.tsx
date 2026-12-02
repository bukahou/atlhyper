"use client";

/**
 * AtlHyper 的调查：根因与把握、证实了 / 排除了 / 还不确定三栏（每条带依据）、下一步的改动、调查过程。
 * 没查过时可以开始调查；正在查时显示进行中（查询 3 秒一刷）。要 ai.analyze，没有时原地上锁。
 */
import { aiCodeMessage } from "@/lib/ai-error";
import { toast } from "sonner";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { IncidentInvestigation, InvestigationPoint } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { investigationQuery } from "@/queries/aiops";
import { triggerAnalysisMutation } from "@/queries/aiops-ai";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { delayLabel } from "@/ui/incidents/format";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { setAskDraft } from "@/ui/ask/pending";
import { paths } from "@/ui/paths";
import { QueryBlock } from "@/ui/states/QueryBlock";

function Points({ points, empty }: { points: InvestigationPoint[]; empty: string }) {
  if (points.length === 0) return <p className="mut2">{empty}</p>;
  return (
    <ul>
      {points.map((p, i) => (
        <li key={i}>
          <b>{p.statement}</b>
          <small>{p.basis}</small>
        </li>
      ))}
    </ul>
  );
}

function Findings({ x }: { x: IncidentInvestigation }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const now = useNow(60_000);
  const f = x.findings;
  return (
    <div className="inv">
      <div className="inv-root">
        <span className="mut2">{s.root}</span>
        <b>{f.rootCause.statement || f.summary}</b>
        {x.structured && <Tag>{fill(s.confidence, { pct: Math.round(f.confidence * 100) })}</Tag>}
      </div>
      {x.structured ? (
        <>
          {f.summary && <p className="inv-sum">{f.summary}</p>}
          <div className="inv-cols">
            {(["confirmed", "ruledOut", "open"] as const).map((k) => (
              <section key={k} className={`inv-col ${k}`}>
                <h3>{s.columns[k]}</h3>
                <Points points={f[k]} empty={s.nothing} />
              </section>
            ))}
          </div>
        </>
      ) : (
        <p className="inv-sum">
          {f.summary} <span className="mut2">{s.legacy}</span>
        </p>
      )}
      {x.proposals.length > 0 && (
        <section className="inv-next">
          <h3>{s.proposals}</h3>
          <ol>
            {x.proposals.map((p, i) => (
              <li key={i}>
                <b>{p.title}</b>
                <small>{p.rationale}</small>
                {p.command && <code>{p.command}</code>}
              </li>
            ))}
          </ol>
        </section>
      )}
      {x.steps.length > 0 && (
        <details className="inv-steps">
          <summary>{fill(s.steps, { n: x.steps.length })}</summary>
          <ol>
            {x.steps.map((st, i) => (
              <li key={i}>
                <b>{t.ui.ask.tools[st.tool] ?? st.tool}</b>
                {st.target && <span className="mono"> · {st.target}</span>}
                {st.summary && (
                  <details>
                    <summary className="xs mut2">{t.ui.ask.stepResult}</summary>
                    <span className="xs">{st.summary}</span>
                  </details>
                )}
              </li>
            ))}
          </ol>
        </details>
      )}
      <p className="inv-meta">{fill(s.meta, { time: shortDateTime(x.startedAt, now), d: delayLabel(x.durationMs / 1000, t.ui.incidents.chain.delay), model: x.model })}</p>
    </div>
  );
}

export function InvestigationCard({ id, subject }: { id: string; subject: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const can = useCan();
  const ready = useSessionReady();
  const allowed = can("ai.analyze");
  const query = useQuery(investigationQuery(id, ready && allowed));
  const start = useMutation(triggerAnalysisMutation(id));
  const now = useNow(60_000);
  return (
    <Card
      title={s.title}
      aside={
        can("ai.chat") && (
          <Btn small icon="spark" href={paths.ask()} onClick={() => setAskDraft(fill(s.followUpQ, { id, subject }))}>
            {s.followUp}
          </Btn>
        )
      }
      className="c12"
    >
      {!allowed ? (
        <div className="card-bd">
          <Locked need="ai.analyze" />
        </div>
      ) : (
        <QueryBlock query={query}>
          {(x) => {
            switch (x.status) {
              case "done":
                return <Findings x={x} />;
              case "running":
                return <div className="card-bd mut2">{fill(s.running, { time: shortDateTime(x.startedAt, now) })}</div>;
              default:
                return (
                  <div className="card-bd row wrap">
                    <span className="mut2">{x.status === "failed" ? fill(s.failed, { reason: aiCodeMessage(x.errorCode || undefined, t.aiops.ai) }) : s.none}</span>
                    <Btn small variant="primary" icon="spark" onClick={() => start.mutate(undefined, { onError: () => toast.error(s.startFailed) })} disabled={start.isPending}>
                      {x.status === "failed" ? s.retry : s.start}
                    </Btn>
                  </div>
                );
            }
          }}
        </QueryBlock>
      )}
    </Card>
  );
}
