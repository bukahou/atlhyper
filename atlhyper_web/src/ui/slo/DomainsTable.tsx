"use client";

/**
 * 对外入口表：状态点 + 域名、状态条（后端按目标判）、可用性、P95、错误预算还剩、达标与否。
 * 可用性、P95、预算、达标都是目标窗口里的（后端给 targetSummary），表头写明窗口；没有数据的写「—」。
 * 目标窗口的读数只是已观测的后端的（后端给 targetCoverage.basis）时，入口名后面写「已观测 N/M 个后端」，悬停看缺的后端与原因。
 */
import { EnvGroupTag } from "@/ui/identity/EnvGroupTag";
import { useEnvChoice } from "@/ui/hooks/useEnvGroup";
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Dot, MeterValue, Tag, type Tone } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { budgetLeftText, targetSpanText } from "@/ui/slo/budget";
import { coverageNote } from "@/ui/slo/coverage";

const TONE: Record<string, Tone> = { healthy: "ok", warning: "warn", critical: "crit" };

export function DomainsTable({
  domains,
  windowDays,
  selected,
  onSelect,
  compact = false,
}: {
  domains: DomainSLOV2[];
  /** 各入口的目标窗口（天），后端汇总给；不一样时为 0 */
  windowDays: number;
  selected: string;
  onSelect: (host: string) => void;
  /** 总览里的窄版：只有入口、最近 24 小时的状态格（每小时一格）、可用性、P95 */
  compact?: boolean;
}) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const units = t.ui.services.units;
  // 几个环境的混在一起列时才写明是哪个
  const showEnv = [useEnvChoice().group === "", compact].some(Boolean);
  const target = targetSpanText(windowDays, s.targetSpan);
  const columns = compact
    ? [
        // 状态格写在入口名下面：分成两列时最右边的 P95 会被切掉
        { key: "name", header: `${s.table.entry} · ${s.table.bars24h}`, width: "minmax(170px,1fr)" },
        { key: "availability", header: fill(s.table.availability, { target }), width: "118px", align: "right" as const },
        { key: "p95", header: fill(s.table.p95, { target }), width: "78px", align: "right" as const },
      ]
    : [
        { key: "name", header: s.table.entry, width: "minmax(170px,1.2fr)" },
        { key: "bars", header: s.table.bars, width: "minmax(160px,1.8fr)" },
        { key: "availability", header: fill(s.table.availability, { target }), width: "118px", align: "right" as const },
        { key: "p95", header: fill(s.table.p95, { target }), width: "100px", align: "right" as const },
        { key: "budget", header: fill(s.table.budget, { target }), width: "minmax(150px,1.2fr)" },
        { key: "status", header: "", width: "84px", align: "right" as const },
      ];
  return (
    <Table
      label={s.table.title}
      dense={compact}
      columns={columns}
      rows={domains.map((d) => {
        const tone = TONE[d.status] ?? "";
        const budgetTone: Tone = d.status === "healthy" ? "" : tone;
        const m = d.targetSummary;
        const bars = (
          <span className="bars" role="img" aria-label={fill(compact ? s.barsAria24h : s.barsAria, { host: d.domain })}>
            {((compact ? d.bars24h : d.bars7d) ?? []).map((b) => (
              <i key={b.from} className={b.state === "ok" ? undefined : b.state} title={new Date(b.from).toLocaleString()} />
            ))}
          </span>
        );
        const name = (
          <span className="nm">
            <Dot tone={tone} />
            <b className={d.domain === selected ? "mono" : undefined}>{d.domain}</b>
            {!compact && d.targetCoverage?.basis === "observed_backends" && (
              <small className="mut2" title={coverageNote(d.targetCoverage, fill(s.coverage.scopeTarget, { days: d.target.windowDays }), s.coverage)}>
                {fill(s.coverage.tableMark, { included: d.targetCoverage.included, expected: d.targetCoverage.expected })}
              </small>
            )}
            {showEnv && <EnvGroupTag group={d.envGroup} />}
          </span>
        );
        return {
          key: d.domain,
          onClick: () => onSelect(d.domain),
          cells: {
            name: compact ? <span className="stack">{name}{bars}</span> : name,
            bars,
            availability: <span className="num">{m ? `${Number(m.availability.toFixed(2))}%` : "—"}</span>,
            p95: (
              <span className="num" title={m?.p95Estimated ? s.estimated.note : undefined}>
                {m ? (m.p95Estimated ? fill(s.estimated.value, { ms: msText(m.p95Latency, units) }) : msText(m.p95Latency, units)) : "—"}
              </span>
            ),
            budget:
              d.errorBudgetRemaining === null ? (
                <span className="num">—</span>
              ) : (
                <MeterValue value={Math.max(0, d.errorBudgetRemaining)} tone={budgetTone}>
                  {budgetLeftText(d.errorBudgetRemaining, s.budgetExhausted)}
                </MeterValue>
              ),
            status: <Tag tone={d.status === "healthy" ? "" : tone}>{m && d.partialData?.enough === false ? s.tooEarly : (s.status[d.status] ?? d.status)}</Tag>,
          },
        };
      })}
    />
  );
}
