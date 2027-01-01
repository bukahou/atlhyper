"use client";

/**
 * 三张图 + 发布：图上的竖线是这个服务（背后的工作负载）的发布，图下面一行列着时刻；点一次，就在图下面看那一次换了什么、
 * 前后各一段时间的请求数、错误率、P95、P99（后端按时间窗算好），以及发布后变没变坏（后端按这个服务平时的范围判，样本不够时只给数）。
 * 发布与对比与详情同一个时间窗。时刻先列最近几次，其余收着；图上挤在一起的合成一条。这段时间没有发布时这一行不出现。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ServiceHistory } from "@/api/observe-apm";
import type { ServiceDetailView, ServiceRelease } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { serviceReleasesQuery } from "@/queries/services";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { useIdentity } from "@/ui/identity/useIdentity";
import { Chip } from "@/ui/primitives/basic";
import { Card, CardBody } from "@/ui/primitives/layout";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Table } from "@/ui/primitives/table";
import { singleRow } from "@/ui/resources/change-text";
import { ChangeRow } from "@/ui/resources/ChangeRow";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { releaseVerdictText } from "@/ui/services/release-verdict";
import { UsualRanges } from "./ServiceAbnormal";
import { ServiceCharts } from "./ServiceCharts";
import { StoredServiceCharts } from "./StoredServiceCharts";

/** 发布时刻先列最近几次 */
const RELEASES_SHOWN = 5;

/** history：自己选的一段早到要由主控存着的给时，图画它，发布照样标 */
export function ServiceChartsWithReleases({ detail: v, history }: { detail: ServiceDetailView; history?: ServiceHistory }) {
  const { t } = useI18n();
  const r = t.ui.services.detail.releases;
  const now = useNow(60_000);
  const { color } = useIdentity()(v.service);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(serviceReleasesQuery(clusterId, v.service.namespace, v.service.name, uiRangeParams(range)));
  const [picked, setPicked] = useState("");
  const releases = query.data?.releases ?? [];
  const selected = releases.find((x) => x.change.id === picked);
  const marks = releases.map((x) => ({
    t: Date.parse(x.at),
    label: fill(r.mark, { at: shortDateTime(x.at, now) }),
    on: x === selected,
    onSelect: () => setPicked(x.change.id),
  }));
  const mergedMark = (n: number, latest: { t: number }) => ({ label: fill(r.marks, { n, at: shortDateTime(new Date(latest.t).toISOString(), now) }), text: fill(r.marksText, { n }) });
  const times = useFirstRows(releases, RELEASES_SHOWN);
  // 在图上点了收着的那几次时，把它也列出来
  const chips = selected && !times.shown.includes(selected) ? [...times.shown, selected] : times.shown;
  const foot = query.isError ? <Card><LoadFailed query={query} /></Card> : query.data && releases.length > 0 && (
    <Card className="svc-rel">
      <div className="svc-rel-ln">
        <b title={fill(r.aside, { m: query.data.sideMinutes })}>{r.title}</b>
        {chips.map((x) => (
          <Chip key={x.change.id} on={x === selected} onClick={() => setPicked(x === selected ? "" : x.change.id)}>
            {shortDateTime(x.at, now)}
          </Chip>
        ))}
        {times.more}
      </div>
      {selected && (
        <CardBody>
          <ReleaseDetail release={selected} limits={{ minutes: query.data.verdictMinMinutes, requests: query.data.verdictMinRequests }} now={now} />
        </CardBody>
      )}
    </Card>
  );
  if (history) return <StoredServiceCharts history={history} color={color} marks={marks} mergedMark={mergedMark} foot={foot} />;
  return <ServiceCharts detail={v} marks={marks} mergedMark={mergedMark} foot={<>{foot}<UsualRanges items={v.abnormal} ranges={v.ranges} onCharts /></>} />;
}

const METRICS = ["requests", "errorPct", "p95Ms", "p99Ms"] as const;

const minutesOf = (w: { from: string; to: string }) => Math.max(0, Math.round((Date.parse(w.to) - Date.parse(w.from)) / 60_000));

function ReleaseDetail({ release, limits, now }: { release: ServiceRelease; limits: { minutes: number; requests: number }; now: Date }) {
  const { t } = useI18n();
  const r = t.ui.services.detail.releases;
  const units = t.ui.services.units;
  const cmp = release.compare;
  const verdict = releaseVerdictText(cmp, limits, r, units);
  const cell = (w: NonNullable<NonNullable<ServiceRelease["compare"]>["before"]>, pick: "requests" | "errorPct" | "p95Ms" | "p99Ms") => {
    if (w.requests === 0) return pick === "requests" ? "0" : "—";
    if (pick === "requests") return String(w.estimatedRequests ?? w.requests);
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
          columns={[{ key: "when", header: "", width: "minmax(150px,1.6fr)", wrap: true }, ...METRICS.map((k) => ({ key: k, header: r[k], width: "minmax(64px,1fr)", align: "right" as const }))]}
          rows={[
            // 几分钟照后端取的那一段写：刚发布的只到现在，后面又发了一版的只到那一版
            { key: "before", when: fill(r.before, { m: minutesOf(cmp.before) }), w: cmp.before },
            // 前后有一边高过平时时后端才给：看是不是发布前就那样
            ...(cmp.lately ? [{ key: "lately", when: fill(r.lately, { m: minutesOf(cmp.lately) }), w: cmp.lately }] : []),
            // 换得慢、先放一成的，后端从换完之后重新看一段
            { key: "after", when: fill(cmp.after.from > cmp.before.to ? r.settled : r.after, { m: minutesOf(cmp.after) }), w: cmp.after },
            // 整个发布后看着变差时后端才给：看是换版那几分钟的事还是新版的事
            ...(cmp.settled && cmp.settled.from !== cmp.after.from ? [{ key: "settled", when: fill(r.settled, { m: minutesOf(cmp.settled) }), w: cmp.settled }] : []),
          ].map(({ key, when, w }) => ({ key, cells: { when, ...Object.fromEntries(METRICS.map((k) => [k, <span key={k} className="mono">{cell(w, k)}</span>])) } }))}
        />
      )}
      {cmp && cmp.status === "ok" && (cmp.before?.requests === 0 || cmp.after?.requests === 0) && <p className="sm mut2">{r.noRequests}</p>}
      {verdict && <p className={`sm ${verdict.tone === "crit" ? "hot" : verdict.tone === "ok" ? "" : "mut2"}`}>{verdict.text}</p>}
    </div>
  );
}
