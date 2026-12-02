"use client";

/**
 * 故障链选中那一环的证据：一句判断（为什么说是它 / 为什么排除它），下面几节原始证据（一条条，或名称 → 值）。
 * 都是后端给的代码与数，这里只管写法。
 */
import { useQuery } from "@tanstack/react-query";
import type { EvidenceRow } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { laneEvidenceQuery } from "@/queries/aiops";
import { msText, rpsText } from "@/ui/format/number";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Dot } from "@/ui/primitives/basic";
import { QueryBlock } from "@/ui/states/QueryBlock";

const tone = (t: string) => (t === "warn" || t === "crit" ? t : "");

export function EvidencePanel({ incidentId, lane, name }: { incidentId: string; lane: string; name: string }) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence;
  const text = usePhraseText();
  const query = useQuery(laneEvidenceQuery(incidentId, lane));
  const value = (r: EvidenceRow) => {
    if (r.value === null) return r.text;
    switch (r.unit) {
      case "ms":
        return msText(r.value, t.ui.services.units);
      case "rps":
        return rpsText(r.value, t.ui.services.units.perSec);
      case "percent":
        return `${r.value.toFixed(2)}%`;
      default:
        return String(r.value);
    }
  };
  return (
    <div className="evidence">
      <div className="evidence-hd">
        <b className="mono">{name}</b>
        <span>{e.title}</span>
      </div>
      <QueryBlock query={query}>
        {(x) => (
          <>
            {x.why && (
              <p className={`evidence-why ${tone(x.why.tone)}`}>
                <Dot tone={tone(x.why.tone)} />
                {text(x.why.phrase)}
              </p>
            )}
            {x.sections.length === 0 && <div className="empty">{e.empty}</div>}
            <div className="evidence-grid">
              {x.sections.map((s, i) => (
                <section key={i}>
                  <h3>{text(s.title)}</h3>
                  {s.kind === "list" ? (
                    <ul>
                      {s.items.map((it, j) => (
                        <li key={j}>
                          <Dot tone={tone(it.tone)} />
                          <span>
                            {text(it.text)}
                            {it.sub && <small>{text(it.sub)}</small>}
                          </span>
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <dl>
                      {s.rows.map((r, j) => (
                        <div key={j}>
                          <dt>
                            {tone(r.tone) && <Dot tone={tone(r.tone)} />}
                            {text(r.label)}
                          </dt>
                          <dd className="num">{value(r)}</dd>
                        </div>
                      ))}
                    </dl>
                  )}
                </section>
              ))}
            </div>
          </>
        )}
      </QueryBlock>
    </div>
  );
}
