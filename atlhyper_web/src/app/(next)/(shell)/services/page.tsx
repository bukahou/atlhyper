"use client";

/**
 * 服务清单（/services）：按应用与环境分块，有问题的在前；没有链路数据的收成一行。最上面搜索、按命名空间筛、换到依赖图与接入体检。
 * 看哪个环境跟最上面选的，数按顶栏的时间范围。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { isFiltering, shownApps, shownUntraced } from "@/lib/services/filter";
import { insightQuery } from "@/queries/insight";
import { serviceRowsQuery } from "@/queries/services";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/time";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Hint } from "@/ui/primitives/Hint";
import { Icon } from "@/ui/primitives/icons";
import { Card } from "@/ui/primitives/layout";
import { AppBlock } from "@/ui/services/AppBlock";
import { asOfText } from "@/ui/services/as-of";
import { ServicesViewSwitch } from "@/ui/services/ServicesViewSwitch";
import { UntracedServices } from "@/ui/services/UntracedServices";
import { useCrumbs } from "@/ui/shell/crumbs";
import { NoMatch } from "@/ui/states/NoMatch";
import { QueryBlock } from "@/ui/states/QueryBlock";

export default function ServicesPage() {
  const { t } = useI18n();
  const s = t.ui.services;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const now = useNow(60_000);
  const envGroup = useEnvGroup();
  const query = useQuery(serviceRowsQuery(clusterId, uiRangeParams(range), envGroup));
  const insight = useQuery(insightQuery("services", clusterId, "", envGroup !== null, uiRangeParams(range), { env_group: envGroup ?? "" }));
  const [text, setText] = useState("");
  const [namespace, setNamespace] = useState("");
  const filter = { text, namespace };
  const d = query.data;
  const apps = shownApps(d?.apps ?? [], filter);
  const untraced = shownUntraced(d?.untraced ?? [], filter);
  const asOf = asOfText(d?.window, s.asOf, now);
  const namespaces = d?.facets.namespaces ?? [];
  return (
    <main className="content wide">
      <div className="c12 log-head svc-head">
        <h1>{s.title}</h1>
        <label className="ask-box">
          <Icon name="search" />
          <input type="text" value={text} onChange={(e) => setText(e.target.value)} placeholder={s.search} aria-label={s.search} autoComplete="off" />
        </label>
        {(namespaces.length > 1 || namespace !== "") && (
          <select className="chip" aria-label={s.cols.namespace} value={namespace} onChange={(e) => setNamespace(e.target.value)}>
            <option value="">{s.allNamespaces}</option>
            {namespaces.map((f) => <option key={f.name} value={f.name}>{`${f.name} · ${f.count}`}</option>)}
          </select>
        )}
        <ServicesViewSwitch current="list" />
        {asOf && <small>{asOf}</small>}
        {d && <Hint>{s.how} {fill(s.seriesStep, { step: windowText(d.seriesStepSeconds, t.ui.time.span) })}</Hint>}
      </div>
      <InsightLine query={insight} />
      <div className={d && d.apps.length > 0 ? "c12" : "c12 card"}>
        <QueryBlock signal="traces" query={query} range={range} requireCluster isEmpty={(v) => v.apps.length === 0} empty={s.empty}>
          {() => (apps.length > 0 ? <div className="app-blocks">{apps.map((a) => <AppBlock key={`${a.app}@${a.envGroup}@${a.outside}@${a.singles}`} app={a} withEnv={envGroup === ""} />)}</div> : null)}
        </QueryBlock>
      </div>
      {d && isFiltering(filter) && apps.length + untraced.length === 0 && (
        <Card className="c12"><NoMatch onClear={() => { setText(""); setNamespace(""); }} /></Card>
      )}
      <UntracedServices rows={untraced} filtering={isFiltering(filter)} />
    </main>
  );
}
