"use client";

/**
 * 错误的清单，一种一行：谁、什么错（类型加头一句）、是不是新的、从什么时候起、几次（小柱子）、影响的请求、最近一次。先后由后端给，新出现的在前。点一行去这一种的详情。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import type { ErrorGroupList } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { SparkBars } from "@/ui/charts/SparkBars";
import { errorStateTone, errorSubline, errorTitle } from "@/ui/errors/format";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { paths, type PathRange } from "@/lib/paths";
import { NeedText } from "@/ui/states/Locked";
import { NoMatch } from "@/ui/states/NoMatch";
import { isOutside } from "@/ui/services/outside";

/** keepRange：列表按固定的一段时间显示时，点进详情也带着这一段 */
export function ErrorsTable({ list, onClearFilters, keepRange }: { list: ErrorGroupList; /** 现在筛着时给 */ onClearFilters?: () => void; keepRange: PathRange }) {
  const { t } = useI18n();
  const showEnv = list.environments.length > 1;
  const s = t.ui.errors;
  const c = s.table;
  const now = useNow(60_000);
  return (
    <Card className="c12 err-list">
      {list.items.length === 0 ? (
        onClearFilters ? <NoMatch onClear={onClearFilters} /> : <div className="empty">{c.empty}</div>
      ) : (
        <Table
          ownPhone
          label={c.title}
          dense
          columns={[
            { key: "service", header: c.colService, width: "minmax(120px,0.8fr)" },
            { key: "error", header: c.colError, width: "minmax(220px,3fr)" },
            { key: "state", header: "", width: "76px" },
            { key: "first", header: c.colFirst, width: "104px", align: "right" },
            { key: "count", header: c.colCount, width: "minmax(130px,0.9fr)" },
            { key: "affected", header: c.colAffected, width: "100px", align: "right" },
            { key: "last", header: c.colLast, width: "104px", align: "right" },
          ]}
          rows={list.items.map((it) => {
            const title = errorTitle(it, c);
            const where = errorSubline(it, c);
            return {
              key: it.fingerprint,
              href: paths.error(it.fingerprint, keepRange),
              // 上下游各算一种的（后端按操作名对上，只给有 traces.read 的人）；行本身是链接，这里只写一句，点进详情能跳过去
              note: it.related.length > 0 ? it.related.map((r) => fill(s.related[r.direction] ?? "", { service: r.service })).join(t.ui.join.sentence) : undefined,
              cells: {
                service: (
                  <span className="row wrap">
                    <ServiceName name={it.service} namespace={it.namespace} environment={it.environment} withEnv={showEnv} small />
                    {isOutside(it.namespace) && <Tag line>{t.ui.services.outside.unknown}</Tag>}
                  </span>
                ),
                // 错误类型与它说的头一句；在哪个操作上、状态码停上去看，没有原文时直接写
                error: (
                  <span className="err-one" title={[title, where, it.sampleMessage].filter(Boolean).join("\n")}>
                    <b className="mono">{title}</b>
                    <span>{it.sampleMessage || where}</span>
                    {it.class === "client" && <Tag line>{s.classes.client}</Tag>}
                  </span>
                ),
                state: <Tag tone={errorStateTone(it.state, it.class)}>{s.states[it.state]}</Tag>,
                first: <span className="num"><i>{c.since} </i>{shortDateTime(it.firstSeen, now)}</span>,
                count: (
                  <span className="sp">
                    <SparkBars values={it.series} tone={errorStateTone(it.state, it.class)} />
                    <em>{fill(c.count, { n: grouped(it.count) })}</em>
                  </span>
                ),
                affected: <span className="num" title={fill(c.affected, { n: grouped(it.affectedRequests.count), pct: it.affectedRequests.pct })}>{it.affectedRequests.pct}%</span>,
                last: <span className="num">{shortDateTime(it.lastSeen, now)}</span>,
              },
            };
          })}
        />
      )}
      {(list.contentHidden || list.truncated) && (
        <div className="card-ft">
          {list.contentHidden && <span><NeedText need="traces.read" text={c.contentHidden} /></span>}
          {list.truncated && <span>{c.truncated}</span>}
        </div>
      )}
    </Card>
  );
}
