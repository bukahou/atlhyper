"use client";

/**
 * 对外入口表：状态点 + 域名、最近 7 天的状态条（每 6 小时一格，后端按目标判）、可用性、P95、错误预算还剩、达标与否。
 */
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Dot, MeterValue, Tag, type Tone } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";

const TONE: Record<string, Tone> = { healthy: "ok", warning: "warn", critical: "crit" };

export function DomainsTable({ domains, selected, onSelect }: { domains: DomainSLOV2[]; selected: string; onSelect: (host: string) => void }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const units = t.ui.services.units;
  return (
    <Table
      label={s.table.title}
      columns={[
        { key: "name", header: s.table.entry, width: "minmax(170px,1.2fr)" },
        { key: "bars", header: s.table.bars, width: "minmax(160px,1.8fr)" },
        { key: "availability", header: s.table.availability, width: "80px", align: "right" },
        { key: "p95", header: s.table.p95, width: "90px", align: "right" },
        { key: "budget", header: s.table.budget, width: "minmax(130px,1.2fr)" },
        { key: "status", header: "", width: "84px", align: "right" },
      ]}
      rows={domains.map((d) => {
        const tone = TONE[d.status] ?? "";
        const budgetTone: Tone = d.status === "healthy" ? "" : tone;
        return {
          key: d.domain,
          onClick: () => onSelect(d.domain),
          cells: {
            name: (
              <span className="nm">
                <Dot tone={tone} />
                <b className={d.domain === selected ? "mono" : undefined}>{d.domain}</b>
              </span>
            ),
            bars: (
              <span className="bars" role="img" aria-label={fill(s.barsAria, { host: d.domain })}>
                {(d.bars7d ?? []).map((b) => (
                  <i key={b.from} className={b.state === "ok" ? undefined : b.state} title={new Date(b.from).toLocaleString()} />
                ))}
              </span>
            ),
            availability: <span className="num">{d.summary ? `${Number(d.summary.availability.toFixed(2))}%` : "—"}</span>,
            p95: <span className="num">{d.summary ? msText(d.summary.p95Latency, units) : "—"}</span>,
            budget: (
              <MeterValue value={Math.max(0, d.errorBudgetRemaining)} tone={budgetTone}>
                {Math.round(d.errorBudgetRemaining)}%
              </MeterValue>
            ),
            status: <Tag tone={d.status === "healthy" ? "" : tone}>{s.status[d.status] ?? d.status}</Tag>,
          },
        };
      })}
    />
  );
}
