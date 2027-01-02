"use client";

/**
 * SLO 页的表：网址（下面写是哪个应用、哪个环境，有要紧的标签时也写在这里）、最近 7 天、成功率、P95 / 目标、还能错多少。
 * 成功率、P95、还能错多少都是目标窗口里的，先后也由后端排；没有请求的只有从外面打开的结果。点一行在右边看它。
 */
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { EnvGroupTag } from "@/ui/identity/EnvGroupTag";
import { EnvTag } from "@/ui/identity/ServiceName";
import { useIdentity } from "@/ui/identity/useIdentity";
import type { Tone } from "@/types/tone";
import { Dot, MeterValue, Tag } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { availabilityText, budgetLeftText, msPair, targetSpanText } from "@/ui/slo/budget";
import { coverageMark, coverageNote } from "@/ui/slo/coverage";
import { ProbeTag } from "@/ui/slo/probe-tag";

const STATUS_TONE: Record<string, Tone> = { healthy: "ok", warning: "warn", critical: "crit" };
/** 一行最前面那个点：从外面打不开的一律红，其余看达没达标 */
export const domainTone = (d: DomainSLOV2): Tone => (d.probe?.state === "down" ? "crit" : (STATUS_TONE[d.status] ?? ""));

const LEFT_TONE: Record<string, Tone> = { ok: "ok", warn: "warn", crit: "crit" };

export function DomainsTable({ domains, selected, onSelect }: { domains: DomainSLOV2[]; selected: string; onSelect: (host: string) => void }) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const s = t.ui.slo;
  const units = t.ui.services.units;
  return (
    <Table
      ownPhone
      label={s.table.title}
      columns={[
        { key: "name", header: s.table.entry, width: "minmax(190px,1.5fr)" },
        { key: "bars", header: s.table.bars, width: "minmax(96px,1.2fr)" },
        { key: "availability", header: s.table.availability, width: "84px", align: "right" },
        { key: "p95", header: s.table.p95, width: "148px", align: "right", wrap: true },
        { key: "left", header: s.table.left, width: "minmax(120px,1fr)" },
      ]}
      rows={domains.map((d) => {
        const m = d.targetSummary;
        const p95 = m && msPair(m.p95Latency, d.target.p95Latency, units);
        // 失败太多是红的，只是慢是黄的
        const reading = (what: DomainSLOV2["missed"][number], tone: string) => (d.missed.includes(what) ? `num over ${tone}` : "num");
        return {
          key: d.domain,
          selected: d.domain === selected,
          onClick: () => onSelect(d.domain),
          cells: {
            name: <Entry d={d} />,
            bars: m && (
              <span className="bars" role="img" aria-label={fill(s.barsAria, { host: d.domain })}>
                {d.bars7d.map((b) => <i key={b.from} className={b.state === "ok" ? undefined : b.state} title={shortDateTime(b.from, now)} />)}
              </span>
            ),
            availability: <span className={reading("availability", "crit")}>{m ? availabilityText(m.availability) : "—"}</span>,
            p95: p95 ? (
              <span className={reading("latency", "warn")} title={m.p95Estimated ? s.estimated.note : undefined}>
                {m.p95Estimated ? fill(s.estimated.value, { ms: p95.now }) : p95.now} <small className="mut2">/ {p95.target}</small>
              </span>
            ) : (
              <span className="num">—</span>
            ),
            left: <Left d={d} />,
          },
        };
      })}
    />
  );
}

function Entry({ d }: { d: DomainSLOV2 }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const identify = useIdentity();
  const service = d.services.find((x) => x.namespace);
  const of = service && identify({ name: service.serviceName, namespace: service.namespace });
  const nameOf = (ref: { name: string; namespace?: string }) => identify(ref).short;
  const mark = coverageMark(d.targetCoverage, s.coverage, nameOf);
  return (
    <span className="slo-entry">
      <Dot tone={domainTone(d)} />
      <b>{d.domain}</b>
      <span>
        {of && (of.app || service.namespace)}
        {of?.known ? <EnvTag of={of} /> : <EnvGroupTag group={d.envGroup} />}
        {(d.status === "warning" || d.status === "critical") && <Tag tone={STATUS_TONE[d.status]}>{s.status[d.status]}</Tag>}
        {d.probeInList && d.probe && <ProbeTag of={d.probe} />}
        {mark && <small title={coverageNote(d.targetCoverage, fill(s.coverage.scopeTarget, { days: d.target.windowDays }), s.coverage, nameOf)}>{mark}</small>}
      </span>
    </span>
  );
}

/** 还能错多少：颜色按后端判的剩得多不多；说不出来的写为什么 */
function Left({ d }: { d: DomainSLOV2 }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  if (d.errorBudgetRemaining === null) {
    const why = d.outlook.code === "too_early" ? s.tooEarly : d.outlook.code === "not_collected" ? s.table.notCollected : s.table.noRequests;
    return <span className="mut2" title={targetSpanText(d.target.windowDays, s.targetSpan)}>{why}</span>;
  }
  return (
    <MeterValue value={Math.max(0, d.errorBudgetRemaining)} tone={LEFT_TONE[d.outlook.tone] ?? ""}>
      {budgetLeftText(d.errorBudgetRemaining, s.budgetExhausted)}
    </MeterValue>
  );
}
