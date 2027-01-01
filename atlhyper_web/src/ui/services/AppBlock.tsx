"use client";

/**
 * 服务清单上的一块：一个应用在一组环境里，标题里是整个应用的数，下面一个服务一行（分块、先后、合计都由后端给）。
 * 只有一个服务的应用合在同一块里，没有合计，每行写上自己的环境与命名空间。
 * 失败与 P95 各看各的：后端说哪一项偏高（或发布之后变差的是哪一项）才标出哪一项。
 */
import type { ServiceApp, ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { Sparkline, SparkValue } from "@/ui/charts/Sparkline";
import { msText, percentText, rpsText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { EnvGroupTag } from "@/ui/identity/EnvGroupTag";
import { ServiceName } from "@/ui/identity/ServiceName";
import { paths } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Dot, Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Table } from "@/ui/primitives/table";
import { releaseWorseText } from "@/ui/release/after-text";
import { AppHealth } from "./AppHealth";
import { namespaceText } from "./outside";
import { OutsideTag } from "./OutsideTag";
import { SamplingTag } from "./SamplingTag";

const toneOf = (t: string): Tone => (t === "warn" || t === "crit" || t === "ok" ? t : "");

/** 一块里先列几个，其余的点开 */
const FIRST = 12;

/** withEnv：几组环境的混在一起时，标题里写上是哪一组 */
export function AppBlock({ app: a, withEnv }: { app: ServiceApp; withEnv: boolean }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const title = a.singles ? s.app.singles : a.app || t.ui.home.apps.unnamed;
  return (
    <Card
      className="app-block"
      title={
        <>
          <b>{title}</b>
          {withEnv && !a.singles && <EnvGroupTag group={a.envGroup} />}
          <small>{fill(s.app.count, { n: a.services.length })}</small>
        </>
      }
      aside={a.total ? <AppTotal app={a} total={a.total} /> : <AppHealth app={a} />}
    >
      <ServiceRows app={a} label={title} />
    </Card>
  );
}

function AppTotal({ app: a, total }: { app: ServiceApp; total: NonNullable<ServiceApp["total"]> }) {
  const { t } = useI18n();
  const s = t.ui.services;
  return (
    <span className="app-total" title={fill(s.app.counted, { names: total.entries.join(t.ui.join.list) })}>
      {total.series.length > 1 && <Sparkline values={total.series} />}
      <span><b>{rpsText(total.rps, s.units.perSec)}</b></span>
      <span>P95 <b>{msText(total.p95Ms, s.units)}</b></span>
      <span>{s.cols.error} <b className={total.errorPct > 0 ? "t-crit" : undefined}>{percentText(total.errorPct, 2)}%</b></span>
      <AppHealth app={a} />
    </span>
  );
}

function ServiceRows({ app: a, label }: { app: ServiceApp; label: string }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const now = useNow(60_000);
  const withEnv = a.singles || a.environments.length > 1;
  const withNamespace = a.singles || a.namespaces.length > 1;
  const ms = (v: number) => msText(v, s.units);
  const { shown, more } = useFirstRows(a.services, FIRST);
  return (
    <>
      <Table
        ownPhone
        dense
        label={label}
        columns={[
          { key: "name", header: s.cols.service, width: "minmax(170px,1.7fr)" },
          { key: "status", header: s.cols.status, width: "84px" },
          { key: "rps", header: s.cols.rps, width: "minmax(130px,1.2fr)" },
          { key: "p95", header: s.cols.p95, width: "minmax(130px,1.2fr)" },
          { key: "error", header: s.cols.error, width: "64px", align: "right" },
          { key: "p50", header: s.cols.p50, width: "76px", align: "right" },
          { key: "p99", header: s.cols.p99, width: "76px", align: "right" },
          { key: "pods", header: s.cols.pods, width: "48px", align: "right" },
        ]}
        rows={shown.map((r) => ({
          key: `${r.namespace}/${r.name}/${r.environment}`,
          // 一行是一个环境：带上这一行的环境打开详情（未标环境带空值），同一个服务另有别的环境时也直接看这一行的
          href: paths.service(r.namespace, r.name, undefined, r.environment),
          // 最近一次发布之后变差了、还没好的：什么时候发布的、哪一项、从多少到多少（后端只在还没好时给）
          note: releaseWorseText(r.release, t.ui.releaseAfter, s.units, t.ui.join, now),
          cells: {
            name: (
              <span className="nm">
                <ServiceName name={r.name} namespace={r.namespace} environment={r.environment} withEnv={withEnv} />
                {withNamespace && <small className="mut2 app-ns">{namespaceText(r.namespace, s)}</small>}
                {r.incidentId && <Tag tone="crit">{s.root}</Tag>}
                <SamplingTag sampling={r.sampling} />
                <OutsideTag outside={r.outside} plain />
              </span>
            ),
            status: <StatusCell row={r} />,
            rps: <SparkValue values={r.series.rps}>{rpsText(r.rps, s.units.perSec)}</SparkValue>,
            p95: <SparkValue values={r.series.p95Ms} tone={hot(r, "slower") ? toneOf(r.status.tone) : ""}>{ms(r.p95Ms)}</SparkValue>,
            error: <span className={hot(r, "errors") ? `num over ${toneOf(r.status.tone)}` : "num"}>{r.errorPct}%</span>,
            p50: <span className="num">{ms(r.p50Ms)}</span>,
            p99: <span className="num">{ms(r.p99Ms)}</span>,
            pods: <span className="num">{r.pods ? `${r.pods.ready} / ${r.pods.total}` : "—"}</span>,
          },
        }))}
      />
      {more}
    </>
  );
}

/** 这一项是不是要标出来：偏高，或最近一次发布之后变差的是它 */
const hot = (r: ServiceRow, kind: "errors" | "slower") => (kind === "errors" ? r.errorsHigh : r.latencyHigh) || !!r.release?.worse.some((w) => w.kind === kind);

function StatusCell({ row: r }: { row: ServiceRow }) {
  const s = useI18n().t.ui.services;
  const text = s.status[r.status.code] ?? r.status.code;
  return (
    <span className="nm" title={text}>
      <Dot tone={toneOf(r.status.tone)} />
      <span className="ell">{text}</span>
    </span>
  );
}
