"use client";

/**
 * 全部错误：类型（没有类型时是出错的地方）、状态码与样例信息、服务、这段时间的次数（迷你曲线）、影响的请求、第一次 / 最近一次、状态。点一行去这一种的详情。
 */
import type { ErrorGroupList } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { Sparkline } from "@/ui/charts/Sparkline";
import { errorStateTone, errorSubline, errorTitle } from "@/ui/errors/format";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { paths, type PathRange } from "@/ui/paths";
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
    <Card title={c.title} aside={<span>{c.aside}</span>} className="c12">
      {list.items.length === 0 ? (
        onClearFilters ? <NoMatch onClear={onClearFilters} /> : <div className="empty">{c.empty}</div>
      ) : (
        <Table
          label={c.title}
          columns={[
            { key: "error", header: c.colError, width: "minmax(240px,2.4fr)", wrap: true },
            { key: "service", header: c.colService, width: "minmax(90px,0.8fr)" },
            { key: "count", header: c.colCount, width: "minmax(130px,1.2fr)" },
            { key: "affected", header: c.colAffected, width: "172px", align: "right" },
            { key: "first", header: c.colFirst, width: "100px", align: "right" },
            { key: "last", header: c.colLast, width: "100px", align: "right" },
            { key: "state", header: "", width: "64px", align: "right" },
          ]}
          rows={list.items.map((it) => ({
            key: it.fingerprint,
            href: paths.error(it.fingerprint, keepRange),
            cells: {
              error: (
                <span className="two">
                  <b className="mono">
                    {errorTitle(it, c)}
                    {it.class === "client" && (
                      <>
                        {" "}
                        <Tag line>{s.classes.client}</Tag>
                      </>
                    )}
                  </b>
                  <small className="clamp2">{errorSubline(it, c, it.sampleMessage)}</small>
                  {/* 上下游各算一种的（后端按操作名对上，只给有 traces.read 的人）；行本身是链接，这里只写一句，点进详情能跳过去 */}
                  {it.related.map((r) => (
                    <small key={r.fingerprint} className="t-warn">
                      {fill(s.related[r.direction] ?? "", { service: r.service })}
                    </small>
                  ))}
                </span>
              ),
              service: (
                <span className="mono mut">
                  {it.service}
                  {isOutside(it.namespace) && <Tag line>{t.ui.services.outside.unknown}</Tag>}
                  {/* 这段时间出过错的环境有两个以上时标出这一种的环境（同名服务的几个环境是几种） */}
                  {showEnv && <Tag line>{it.environment || t.ui.services.env.unlabeled}</Tag>}
                </span>
              ),
              count: (
                <span className="sp">
                  <Sparkline values={it.series} tone={errorStateTone(it.state, it.class)} />
                  <em>{fill(c.count, { n: grouped(it.count) })}</em>
                </span>
              ),
              affected: <span className="num">{fill(c.affected, { n: grouped(it.affectedRequests.count), pct: it.affectedRequests.pct })}</span>,
              first: <span className="num">{shortDateTime(it.firstSeen, now)}</span>,
              last: <span className="num">{shortDateTime(it.lastSeen, now)}</span>,
              state: <Tag tone={errorStateTone(it.state, it.class)}>{s.states[it.state]}</Tag>,
            },
          }))}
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
