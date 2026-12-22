"use client";

/**
 * 概览的三张图 + 发布：图上的竖线是这个服务（背后的工作负载）的发布，点一下在下面的卡片里看那一次换了什么、
 * 前后各一段时间的请求数、错误率、P95、P99（后端按时间窗算好），以及发布后变没变坏（后端按这个服务平时的范围判，样本不够时只给数）。
 * 发布与对比与详情同一个时间窗；默认选最新的一次。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ServiceDetailView, ServiceRelease } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { serviceReleasesQuery } from "@/queries/services";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { Chip } from "@/ui/primitives/basic";
import { Card, CardBody } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { singleRow } from "@/ui/resources/change-text";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { releaseVerdictText } from "@/ui/services/release-verdict";
import { ServiceCharts } from "./ServiceCharts";

export function ServiceChartsWithReleases({ detail: v }: { detail: ServiceDetailView }) {
  const { t } = useI18n();
  const r = t.ui.services.detail.releases;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(serviceReleasesQuery(clusterId, v.service.namespace, v.service.name, uiRangeParams(range)));
  const [picked, setPicked] = useState("");
  const releases = query.data?.releases ?? [];
  const selected = releases.find((x) => x.change.id === picked) ?? releases[0];
  const marks = releases.map((x) => ({
    t: Date.parse(x.at),
    label: fill(r.mark, { at: shortDateTime(x.at, now) }),
    on: x === selected,
    onSelect: () => setPicked(x.change.id),
  }));
  return (
    <>
      <ServiceCharts series={v.series} latencyTarget={v.latencyTarget} marks={marks} />
      <Card title={r.title} aside={<span>{fill(r.aside, { m: query.data?.sideMinutes ?? 30 })}</span>} className="c12">
        <CardBody>
          <QueryBlock query={query} isEmpty={(d) => d.releases.length === 0} empty={query.data?.workload === "" ? r.noWorkload : r.none}>
            {(d) => (
              <div className="stack">
                <div className="row wrap">
                  {d.releases.map((x) => (
                    <Chip key={x.change.id} on={x === selected} onClick={() => setPicked(x.change.id)}>
                      {shortDateTime(x.at, now)}
                    </Chip>
                  ))}
                </div>
                {selected && <ReleaseDetail release={selected} side={d.sideMinutes} limits={{ minutes: d.verdictMinMinutes, requests: d.verdictMinRequests }} now={now} />}
              </div>
            )}
          </QueryBlock>
        </CardBody>
      </Card>
    </>
  );
}

function ReleaseDetail({ release, side, limits, now }: { release: ServiceRelease; side: number; limits: { minutes: number; requests: number }; now: Date }) {
  const { t } = useI18n();
  const r = t.ui.services.detail.releases;
  const units = t.ui.services.units;
  const cmp = release.compare;
  const verdict = releaseVerdictText(cmp?.verdict, limits, r, units);
  const cell = (w: NonNullable<NonNullable<ServiceRelease["compare"]>["before"]>, pick: "requests" | "errorPct" | "p95Ms" | "p99Ms") => {
    if (w.requests === 0) return pick === "requests" ? "0" : "—";
    if (pick === "requests") return String(w.requests);
    if (pick === "errorPct") return `${Number(w.errorPct.toFixed(2))}%`;
    return msText(pick === "p95Ms" ? w.p95Ms : w.p99Ms, units);
  };
  return (
    <div>
      <ChangeRow row={singleRow(release.change)} now={now} />
      {!cmp ? (
        <p className="sm mut2">{r.notCompared}</p>
      ) : cmp.status === "failed" || !cmp.before || !cmp.after ? (
        <p className="sm mut2">{r.failed}</p>
      ) : (
        <Table
          label={r.title}
          columns={[
            { key: "metric", header: "", width: "minmax(80px,1fr)" },
            { key: "before", header: fill(r.before, { m: side }), width: "minmax(120px,1fr)", align: "right" },
            {
              key: "after",
              header: cmp.after.partial ? fill(r.afterPartial, { m: Math.max(0, Math.round((Date.parse(cmp.after.to) - Date.parse(cmp.after.from)) / 60_000)) }) : fill(r.after, { m: side }),
              width: "minmax(120px,1fr)",
              align: "right",
            },
          ]}
          rows={(["requests", "errorPct", "p95Ms", "p99Ms"] as const).map((k) => ({
            key: k,
            cells: { metric: r[k], before: <span className="mono">{cell(cmp.before!, k)}</span>, after: <span className="mono">{cell(cmp.after!, k)}</span> },
          }))}
        />
      )}
      {cmp && cmp.status === "ok" && (cmp.before?.requests === 0 || cmp.after?.requests === 0) && <p className="sm mut2">{r.noRequests}</p>}
      {verdict && <p className={`sm ${verdict.tone === "crit" ? "hot" : verdict.tone === "ok" ? "" : "mut2"}`}>{verdict.text}</p>}
    </div>
  );
}
