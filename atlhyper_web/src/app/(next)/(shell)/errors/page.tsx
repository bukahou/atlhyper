"use client";

/**
 * 错误（/errors）：同一种错误合成一条。状态标签筛选（后端筛）、结论、四个数、每个时段的次数（服务端新出现的标红）、全部错误。
 * 访客也能看（apm.summary.read）；错误信息原文要 traces.read，没有时后端置空。地址里的 ?service= 只看一个服务，
 * ?from=&to= 只看那一段（不跟顶栏，见 usePageRange），?class= 先选服务端的 / 调用方的。
 */
import { useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { ErrorGroupClass, ErrorGroupList, ErrorGroupState } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { errorListQuery } from "@/queries/errors";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { ERROR_CLASSES, ERROR_STATES } from "@/ui/errors/format";
import { fill } from "@/ui/format/template";
import { grouped } from "@/ui/format/number";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { FilterBar, useEnvFilter } from "@/ui/primitives/FilterBar";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { PageHeader, Stat } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths, type PathRange } from "@/ui/paths";
import { ErrorsChart } from "./_parts/ErrorsChart";
import { ErrorsTable } from "./_parts/ErrorsTable";

export default function ErrorsPage() {
  const { t } = useI18n();
  const s = t.ui.errors;
  useCrumbs([{ label: s.crumb }]);
  const router = useRouter();
  const { clusterId } = useCurrentCluster();
  const { range, fixed } = usePageRange();
  const sp = useSearchParams();
  const service = sp.get("service") ?? "";
  // 不带 = 不分命名空间（只带服务名的旧链接）
  const namespace = service && sp.has("namespace") ? (sp.get("namespace") ?? "") : undefined;
  const [state, setState] = useState<ErrorGroupState | "">("");
  const [cls, setCls] = useState<ErrorGroupClass | "">(() => ERROR_CLASSES.find((c) => c === sp.get("class")) ?? "");
  // null = 全部环境；空串 = 未标环境（选项由后端给，两个以上时才出）
  const [env, setEnv] = useState<string | null>(() => sp.get("env"));
  const keepRange: PathRange = fixed ? { from: fixed.from, to: fixed.to } : {};
  const list = useQuery(
    errorListQuery(clusterId, uiRangeParams(range), { ...(state ? { state } : {}), ...(service ? { service, namespace } : {}), ...(cls ? { class: cls } : {}), ...(env !== null ? { env } : {}) }),
  );
  const options = list.data?.services ?? [];
  const envFilter = useEnvFilter(list.data?.environments ?? [], env, setEnv);
  // 结论与下面的四个数、列表同一个范围：同样按服务（及命名空间）、类别、环境筛（状态标签不筛，四个数也不随它变）
  const insight = useQuery(
    insightQuery("errors", clusterId, "", true, uiRangeParams(range), {
      ...(service ? { service, ...(namespace !== undefined ? { namespace } : {}) } : {}),
      ...(cls ? { class: cls } : {}),
      ...(env !== null ? { env } : {}),
    }),
  );
  const clear = () => {
    setState("");
    setCls("");
    setEnv(null);
    if (service) router.replace(paths.errors(undefined, keepRange), { scroll: false });
  };
  const byState = list.data?.summary.byState;
  const byClass = list.data?.summary.byClass;

  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.errors(service ? { name: service, namespace, env } : undefined)} />}
      <InsightLine query={insight} />
      <FilterBar
        groups={[
          {
            key: "state",
            label: t.ui.states.statusLabel,
            value: state,
            options: [{ value: "", label: s.all, count: list.data?.summary.kinds ?? "—" }, ...ERROR_STATES.map((st) => ({ value: st, label: s.states[st], count: byState ? byState[st] : "—" }))],
            onChange: (v) => setState(v as ErrorGroupState | ""),
          },
          {
            key: "class",
            label: s.classLabel,
            value: cls,
            options: [{ value: "", label: s.all }, ...ERROR_CLASSES.map((c) => ({ value: c, label: s.classes[c], count: byClass ? byClass[c].kinds : "—" }))],
            onChange: (v) => setCls(v as ErrorGroupClass | ""),
          },
          envFilter,
          {
            // 选项、选中哪一项、同名的要不要带命名空间都由后端给；按下标取那一项跳转
            key: "service",
            label: s.service,
            value: String(options.findIndex((x) => x.selected)),
            options: [
              { value: "-1", label: s.allServices },
              ...options.map((x, i) => ({ value: String(i), label: fill(x.distinguishBy === "namespace" && !x.anyNamespace ? s.serviceOptionNs : s.serviceOption, { name: x.name, namespace: x.namespace, count: x.count }) })),
            ],
            onChange: (v) => {
              const o = options[Number(v)];
              router.push(paths.errors(o && { name: o.name, namespace: o.anyNamespace ? undefined : o.namespace, env }, keepRange));
            },
            as: "select",
          },
        ]}
      />
      <QueryBlock signal="traces" query={list} range={range} requireCluster>
        {(l) => <ErrorsBody list={l} onClearFilters={state || cls || service || env !== null ? clear : undefined} keepRange={keepRange} onShowClient={cls === "client" ? undefined : () => setCls("client")} />}
      </QueryBlock>
    </main>
  );
}

function ErrorsBody({ list, onClearFilters, keepRange, onShowClient }: { list: ErrorGroupList; onClearFilters?: () => void; keepRange: PathRange; onShowClient?: () => void }) {
  const { t } = useI18n();
  const s = t.ui.errors;
  const sm = list.summary;
  const changed = sm.byState.new + sm.byState.back + sm.byState.rising > 0;
  // 标红只看服务端的：调用方的问题（4xx、被退回）新出现、变多不算出事
  const srv = sm.byClass.server.byState;
  const serverChanged = srv.new + srv.back + srv.rising > 0;
  const cr = list.clientRising;
  return (
    <>
      {/* 调用方的问题变多（后端按与服务端同一套门槛判）：单独一句黄色提示，不标红、不开事件 */}
      {cr && (
        <div className="owner-bar c12">
          <Icon name="err" className="t-warn" />
          <span className="grow t-warn">
            {fill(s.clientRising, { n: cr.kinds, count: grouped(cr.occurrences), days: list.rules.baselineDays, factor: list.rules.risingFactor })}
          </span>
          {onShowClient && <Btn small onClick={onShowClient}>{s.clientRisingShow}</Btn>}
        </div>
      )}
      <Stat
        label={s.stats.kinds}
        value={grouped(sm.kinds)}
        unit={s.stats.kindsUnit}
        note={sm.kinds === 0 ? "" : changed ? fill(s.stats.kindsChanged, { fresh: sm.byState.new, back: sm.byState.back, rising: sm.byState.rising }) : s.stats.kindsCalm}
        tone={serverChanged ? "crit" : ""}
      />
      <Stat label={s.stats.occurrences} value={grouped(sm.occurrences)} unit={s.stats.occurrencesUnit} note={s.stats.occurrencesNote} />
      <Stat label={s.stats.requests} value={sm.errorRequestPct} unit="%" note={s.stats.requestsNote} />
      <Stat
        label={s.stats.top}
        value={sm.topService || s.stats.none}
        note={sm.topService ? fill(s.stats.topNote, { n: grouped(sm.topServiceCount), pct: sm.topServicePct }) : ""}
      />
      <ErrorsChart list={list} />
      <ErrorsTable list={list} onClearFilters={onClearFilters} keepRange={keepRange} />
      <div className="c12 xs mut2 stack">
        <p>{s.howSame}</p>
        <p>{s.howClass}</p>
        <p>
          {fill(s.rules.fresh, { hours: list.rules.freshHours })}
          {t.ui.join.sentence}
          {fill(s.rules.back, { hours: list.rules.quietHours })}
          {t.ui.join.sentence}
          {list.rules.risingApplies ? fill(s.rules.rising, { days: list.rules.baselineDays, factor: list.rules.risingFactor }) : s.rules.noRising}
        </p>
      </div>
    </>
  );
}
