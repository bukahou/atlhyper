"use client";

/**
 * 查到了什么：证实了 / 排除了 / 还不确定三栏，只列一句，点开看依据；定位到代码的另列出错的几处与是新引入的还是老问题。
 * 原因分两行的报告，事件总结放在最上面（主卡只写那两行）；以前的报告总结仍在主卡里
 */
import type { IncidentInvestigation, InvestigationPoint } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Card } from "@/ui/primitives/layout";
import { ReportCode } from "./ReportCode";

const MARK = { confirmed: "✓", ruledOut: "✕", open: "?" } as const;

export function FoundCard({ f }: { f: IncidentInvestigation["findings"] }) {
  const { t } = useI18n();
  const c = t.ui.incidentPage.found;
  const columns = t.ui.incidents.investigation.columns;
  const places = f.codeLocations?.length ?? 0;
  return (
    <Card title={c.title} aside={<span>{c.hint}</span>} className="c12">
      {f.causes && f.summary && <p className="if-sum">{f.summary}</p>}
      <div className="if-cols">
        {(["confirmed", "ruledOut", "open"] as const).map((k) => (
          <section key={k} className={k}>
            <h3><i>{MARK[k]}</i>{columns[k]}</h3>
            {f[k].length === 0 ? <p className="mut2 sm">{c.none}</p> : f[k].map((p, i) => <Point key={i} p={p} />)}
          </section>
        ))}
      </div>
      {(places > 0 || f.codeOrigin) && (
        <details className="if-fold">
          <summary>{places > 0 ? fill(c.code, { n: places }) : c.codeOrigin}{places > 0 && f.codeOrigin && <span>{c.codeOrigin}</span>}</summary>
          <div className="if-fold-bd inv"><ReportCode f={f} /></div>
        </details>
      )}
    </Card>
  );
}

function Point({ p }: { p: InvestigationPoint }) {
  if (!p.basis) return <p className="sm">{p.statement}</p>;
  return (
    <details>
      <summary>{p.statement}</summary>
      <p>{p.basis}</p>
    </details>
  );
}
