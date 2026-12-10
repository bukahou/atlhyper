"use client";

/**
 * 服务表：状态点 + 名字、命名空间、请求量与 P95 的迷你曲线、错误率、P50、P99、Pod、状态标签。
 * 顺序就是后端给的（按影响）；只按命名空间做已加载数据的即时筛选。
 */
import type { ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { SparkValue } from "@/ui/charts/Sparkline";
import { msText, rpsText } from "@/ui/format/number";
import { Dot, Tag, type Tone } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";

const toneOf = (t: string): Tone => (t === "warn" || t === "crit" || t === "ok" ? t : "");

/** compact：总览那张卡片（约半屏宽）里用：不单列命名空间（写在名字下面）、不列 P50，曲线列窄一些，免得出横向滚动条 */
export function ServicesTable({ rows, compact = false }: { rows: ServiceRow[]; compact?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const ms = (v: number) => msText(v, s.units);
  const full = [
    { key: "name", header: s.cols.service, width: "minmax(150px,1.2fr)" },
    { key: "namespace", header: s.cols.namespace, width: "96px" },
    { key: "rps", header: s.cols.rps, width: "minmax(140px,1.3fr)" },
    { key: "error", header: s.cols.error, width: "64px", align: "right" as const },
    { key: "p50", header: s.cols.p50, width: "80px", align: "right" as const },
    { key: "p95", header: s.cols.p95, width: "minmax(140px,1.3fr)" },
    { key: "p99", header: s.cols.p99, width: "80px", align: "right" as const },
    { key: "pods", header: s.cols.pods, width: "56px", align: "right" as const },
    { key: "status", header: "", width: "minmax(64px,auto)", align: "right" as const },
  ];
  const narrow: Record<string, string> = { name: "minmax(130px,1.2fr)", rps: "minmax(96px,1fr)", p95: "minmax(96px,1fr)", p99: "72px" };
  const columns = compact
    ? full.filter((c) => c.key !== "namespace" && c.key !== "p50").map((c) => ({ ...c, width: narrow[c.key] ?? c.width }))
    : full;
  return (
    <Table
      label={s.tableTitle}
      columns={columns}
      rows={rows.map((r) => {
        const tone = toneOf(r.status.tone);
        return {
          key: `${r.namespace}/${r.name}`,
          href: paths.service(r.namespace, r.name),
          cells: {
            name: (
              <span className="nm">
                <Dot tone={tone} />
                {compact ? (
                  <span className="two">
                    <b>{r.name}</b>
                    <small>{r.namespace}</small>
                  </span>
                ) : (
                  <b>{r.name}</b>
                )}
                {r.incidentId && <Tag tone="crit">{s.root}</Tag>}
              </span>
            ),
            namespace: <span className="mut2">{r.namespace}</span>,
            rps: <SparkValue values={r.series.rps}>{rpsText(r.rps, s.units.perSec)}</SparkValue>,
            error: <span className="num">{r.errorPct}%</span>,
            p50: <span className="num">{ms(r.p50Ms)}</span>,
            p95: (
              <SparkValue values={r.series.p95Ms} tone={r.status.code === "slow" ? tone : ""}>
                {ms(r.p95Ms)}
              </SparkValue>
            ),
            p99: <span className="num">{ms(r.p99Ms)}</span>,
            pods: <span className="num">{r.pods ? `${r.pods.ready} / ${r.pods.total}` : "—"}</span>,
            status: <Tag tone={r.status.code === "ok" ? "" : tone}>{s.status[r.status.code] ?? r.status.code}</Tag>,
          },
        };
      })}
    />
  );
}
