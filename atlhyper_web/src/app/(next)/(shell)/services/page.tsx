"use client";

/**
 * 服务列表（/services）：命名空间标签（个数由后端给）、列表 / 依赖图切换、全部服务（按影响排序），
 * 下面另列没有链路数据的服务（命名空间标签同样筛它）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { insightQuery } from "@/queries/insight";
import { serviceRowsQuery } from "@/queries/services";
import { InsightLine } from "@/ui/insight/InsightLine";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/time";
import { Chip, UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { ServicesTable } from "@/ui/services/ServicesTable";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { UntracedServicesTable } from "@/ui/services/UntracedServicesTable";

export default function ServicesPage() {
  const { t } = useI18n();
  const s = t.ui.services;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(serviceRowsQuery(clusterId, uiRangeParams(range)));
  const insight = useQuery(insightQuery("services", clusterId, "", true, uiRangeParams(range)));
  const [ns, setNs] = useState("");
  const total = query.data?.items.length ?? 0;
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={s.title}
        desc={query.data ? fill(s.desc, { count: total }) : ""}
        actions={
          <span className="row wrap">
            <Chip on={ns === ""} onClick={() => setNs("")}>
              {s.all} <b>{total}</b>
            </Chip>
            {(query.data?.facets.namespaces ?? []).map((f) => (
              <Chip key={f.name} on={ns === f.name} onClick={() => setNs(f.name)}>
                {f.name} <b>{f.count}</b>
              </Chip>
            ))}
            <span className="seg">
              <UiLink href={paths.services()} className="on">
                <Icon name="list" />
                {s.list}
              </UiLink>
              <UiLink href={paths.serviceMap()}>
                <Icon name="graph" />
                {s.map}
              </UiLink>
            </span>
          </span>
        }
      />
      <InsightLine query={insight} />
      <Card
        title={s.tableTitle}
        aside={<span>{s.sortHint}{query.data ? ` · ${fill(s.seriesStep, { step: windowText(query.data.seriesStepSeconds, t.ui.time.span) })}` : ""}</span>}
        className="c12"
      >
        <QueryBlock signal="traces" query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={s.empty}>
          {(d) => {
            const rows = ns ? d.items.filter((r) => r.namespace === ns) : d.items;
            return rows.length === 0 ? <div className="empty">{s.noMatch}</div> : <ServicesTable rows={rows} />;
          }}
        </QueryBlock>
      </Card>
      <Card
        title={s.untraced.title}
        aside={query.data ? <span>{fill(s.untraced.aside, { count: query.data.untraced.length })}</span> : null}
        className="c12"
      >
        <QueryBlock query={query} requireCluster isEmpty={(d) => d.untraced.length === 0} empty={s.untraced.empty}>
          {(d) => {
            const rows = ns ? d.untraced.filter((r) => r.namespace === ns) : d.untraced;
            return rows.length === 0 ? <div className="empty">{s.untraced.noMatch}</div> : <UntracedServicesTable rows={rows} />;
          }}
        </QueryBlock>
      </Card>
    </main>
  );
}
