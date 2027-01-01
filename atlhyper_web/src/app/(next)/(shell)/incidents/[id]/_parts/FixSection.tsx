"use client";

/**
 * 建议这样改：每条建议按「− / +」对着线上那个提交的原文写（后端对好）；对不上、读不到原文时只列建议的写法并写明原因。
 * 原文另取，取到之前先列结论里的建议。标明没编译没测试，可复制、可去 GitHub 看那几行
 */
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { CodeFixView, IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { incidentCodeFixesQuery } from "@/queries/aiops";
import { fill } from "@/lib/format/template";
import { Card } from "@/ui/primitives/layout";
import { CODE_ANCHOR } from "./TodoCard";

const SIGN = { same: " ", del: "−", add: "+" } as const;

export function FixSection({ id, reportId, fixes }: { id: string; reportId: number; fixes: NonNullable<IncidentInvestigation["findings"]["codeFixes"]> }) {
  const { t } = useI18n();
  const f = t.ui.incidentPage.fix;
  const query = useQuery(incidentCodeFixesQuery(id, reportId, fixes.length > 0));
  const items: CodeFixView[] = query.data?.items ?? fixes.map((x) => ({ ...x, lines: [], noDiff: query.isError ? "unreadable" : "" }));
  if (items.length === 0) return null;
  return (
    <Card id={CODE_ANCHOR} title={t.ui.glance.proof.code} aside={<span className="mono">{items[0].path}:{items[0].startLine}</span>} className="c12 g-fix">
      <div className="card-bd">
      <Fix x={items[0]} title={items[0].title} />
      {items.length > 1 && (
        <details className="ed-more">
          <summary>{fill(f.more, { n: items.length - 1 })}</summary>
          {items.slice(1).map((x) => <Fix key={x.key} x={x} title={x.title} />)}
        </details>
      )}
      </div>
    </Card>
  );
}

function Fix({ x, title }: { x: CodeFixView; title: string }) {
  const { t } = useI18n();
  const f = t.ui.incidentPage.fix;
  const copy = () =>
    navigator.clipboard.writeText(x.suggestion ?? "").then(
      () => toast.success(f.copied),
      () => toast.error(f.copyFailed),
    );
  return (
    <div className="if-fix">
      <h3>
        {title}
        <span className="mono brk">{x.path}:{x.startLine}</span>
      </h3>
      {title !== x.title && <p>{x.title}</p>}
      <p className="mut2">{x.rationale}</p>
      {x.lines.length > 0 ? (
        <div className="if-diff" tabIndex={0} role="group" aria-label={title}>
          {x.lines.map((l, i) => (
            <div key={i} className={l.op}>
              <i>{l.line}</i>
              <i>{SIGN[l.op]}</i>
              <span>{l.text}</span>
            </div>
          ))}
        </div>
      ) : (
        <>
          {f.noDiff[x.noDiff] && <p className="xs mut2">{f.noDiff[x.noDiff]}</p>}
          {x.suggestion && <pre className="if-diff plain" tabIndex={0}>{x.suggestion}</pre>}
        </>
      )}
      <p className="xs mut2">
        {f.note}
        {x.suggestion && <> · <button type="button" className="ed-link" onClick={copy}>{f.copy}</button></>}
        {x.url && <> · <a className="ed-link" href={x.url} target="_blank" rel="noreferrer">{f.open}</a></>}
      </p>
    </div>
  );
}
