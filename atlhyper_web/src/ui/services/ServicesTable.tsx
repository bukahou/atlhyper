"use client";

/**
 * 服务表：状态（圆点加文字）、名字、命名空间、环境、请求量与 P95 的迷你曲线、错误率、P50、P99、Pod。
 * 状态放在最前面：列多，窄一点的窗口里最右几列要横着滚才看得到，「哪个不正常」不能在那里。
 * 一行 = 命名空间 + 服务名 + 环境（同一个服务在几个环境里有数据时是几行）。
 * 顺序就是后端给的（按影响）；只按命名空间、环境做已加载数据的即时筛选。
 * 错误率与 P95 各看各的：后端说哪一项偏高（或发布之后变差的是哪一项）才标出哪一项。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import type { ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { releaseWorseText } from "@/ui/release/after-text";
import { useNow } from "@/ui/hooks/useNow";
import { SparkValue } from "@/ui/charts/Sparkline";
import { msText, rpsText } from "@/ui/format/number";
import { Dot, Tag, type Tone } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { paths } from "@/ui/paths";
import { SamplingTag } from "./SamplingTag";
import { namespaceText } from "./outside";
import { OutsideTag } from "./OutsideTag";

const toneOf = (t: string): Tone => (t === "warn" || t === "crit" || t === "ok" ? t : "");

/** compact：总览那张卡片（约半屏宽）里用：不单列命名空间（写在名字下面）、不列 P50，曲线列窄一些，免得出横向滚动条 */
export function ServicesTable({ rows, compact = false }: { rows: ServiceRow[]; compact?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const now = useNow(60_000);
  const ms = (v: number) => msText(v, s.units);
  const full = [
    { key: "status", header: s.cols.status, width: "78px" },
    { key: "name", header: s.cols.service, width: "minmax(150px,1.6fr)" },
    { key: "namespace", header: s.cols.namespace, width: "96px" },
    { key: "env", header: s.cols.env, width: "88px" },
    { key: "rps", header: s.cols.rps, width: "minmax(140px,1.3fr)" },
    { key: "error", header: s.cols.error, width: "64px", align: "right" as const },
    { key: "p50", header: s.cols.p50, width: "80px", align: "right" as const },
    { key: "p95", header: s.cols.p95, width: "minmax(140px,1.3fr)" },
    { key: "p99", header: s.cols.p99, width: "80px", align: "right" as const },
    { key: "pods", header: s.cols.pods, width: "56px", align: "right" as const },
  ];
  const narrow: Record<string, string> = { status: "72px", name: "minmax(126px,1.2fr)", rps: "minmax(88px,1fr)", error: "56px", p95: "minmax(92px,1fr)", p99: "64px", pods: "44px" };
  const columns = compact
    ? full.filter((c) => c.key !== "namespace" && c.key !== "env" && c.key !== "p50").map((c) => ({ ...c, width: narrow[c.key] ?? c.width }))
    : full;
  return (
    <Table
      dense
      label={s.tableTitle}
      columns={columns}
      rows={rows.map((r) => {
        const tone = toneOf(r.status.tone);
        const statusText = s.status[r.status.code] ?? r.status.code;
        const worse = (kind: string) => !!r.release?.worse.some((w) => w.kind === kind);
        return {
          key: `${r.namespace}/${r.name}/${r.environment}`,
          // 一行是一个环境：带上这一行的环境打开详情（未标环境带空值），同一个服务另有别的环境时也直接看这一行的
          href: paths.service(r.namespace, r.name, undefined, r.traced ? r.environment : undefined),
          // 最近一次发布之后变差了、还没好的：什么时候发布的、哪一项、从多少到多少（后端只在还没好时给）
          note: releaseWorseText(r.release, t.ui.releaseAfter, s.units, t.ui.join, now),
          cells: {
            status: (
              <span className="nm" title={statusText}>
                <Dot tone={tone} />
                <span style={{ overflow: "hidden", textOverflow: "ellipsis" }}>{statusText}</span>
              </span>
            ),
            name: (
              <span className="nm">
                {/* 窄表没有命名空间与环境两列：写在名字下面 */}
                {compact ? (
                  <span className="two">
                    <ServiceName name={r.name} namespace={r.namespace} environment={r.traced ? r.environment : undefined} small />
                    <small>{[namespaceText(r.namespace, s), r.environment].filter(Boolean).join(" · ")}</small>
                  </span>
                ) : (
                  <ServiceName name={r.name} namespace={r.namespace} environment={r.traced ? r.environment : undefined} />
                )}
                {r.incidentId && <Tag tone="crit">{s.root}</Tag>}
                <SamplingTag sampling={r.sampling} />
                {!compact && <OutsideTag outside={r.outside} plain />}
              </span>
            ),
            namespace: <span className="mut2" title={namespaceText(r.namespace, s)}>{namespaceText(r.namespace, s)}</span>,
            env: r.environment ? <Tag line>{r.environment}</Tag> : <span className="mut2">{s.env.unlabeled}</span>,
            rps: <SparkValue values={r.series.rps}>{rpsText(r.rps, s.units.perSec)}</SparkValue>,
            error: <span className={r.errorsHigh || worse("errors") ? `num over ${tone}` : "num"}>{r.errorPct}%</span>,
            p50: <span className="num">{ms(r.p50Ms)}</span>,
            p95: (
              <SparkValue values={r.series.p95Ms} tone={r.latencyHigh || worse("slower") ? tone : ""}>
                {ms(r.p95Ms)}
              </SparkValue>
            ),
            p99: <span className="num">{ms(r.p99Ms)}</span>,
            pods: <span className="num">{r.pods ? `${r.pods.ready} / ${r.pods.total}` : "—"}</span>,
          },
        };
      })}
    />
  );
}
