"use client";

/**
 * 链路（/traces）：每个接口一行，一共占用时间多的在前；点开一行看它的耗时分布、最慢的与失败的几次，点一次进那条链路。
 * 搜索框按接口、服务名即时筛，写进一条链路的编号就直接打开它。清单只有汇总（0 级可看），一次次的请求要 traces.read。
 * 时间范围跟顶栏；地址里带了 ?from=&to= 时只看那一段（不跟顶栏，见 usePageRange）。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { shownOperations, type OperationFilter } from "@/lib/traces/operations";
import { traceOperationsQuery } from "@/queries/observe-apm";
import type { OperationSort } from "@/types/observe-query";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { useInitialParam } from "@/ui/hooks/useInitialParam";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { paths } from "@/ui/paths";
import { Card } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { OperationsTable } from "./_parts/OperationsTable";
import { TraceFilters, TraceSearch } from "./_parts/TraceFilters";

export default function TracesPage() {
  const s = useI18n().t.ui.traces;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const { range, fixed } = usePageRange();
  const params = uiRangeParams(range);
  const envGroup = useEnvGroup();
  const [text, setText] = useState("");
  const [only, setOnly] = useState<OperationFilter["only"]>("");
  const [sort, setSort] = useState<OperationSort>("");
  // 从服务详情点「看链路」过来时（?service=，同名的不止一个时还带着命名空间）先只看那个服务
  const [service, setService] = useState("");
  useInitialParam("service", setService);
  const [namespace, setNamespace] = useState("");
  useInitialParam("namespace", setNamespace);
  // 从服务详情点一个接口过来时（?operation=）：只留下它，并且开着
  const [operation, setOperation] = useState("");
  useInitialParam("operation", setOperation);
  useInitialParam("operation", setText);
  const query = useQuery(traceOperationsQuery(clusterId, envGroup, sort, params));
  const clear = () => { setText(""); setOnly(""); setService(""); setNamespace(""); };
  return (
    <main className="content wide">
      <TraceSearch text={text} onText={setText} />
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.traces(service ? { name: service, namespace: namespace || undefined, env: null } : undefined)} />}
      <TraceFilters
        data={query.data}
        only={only}
        onOnly={setOnly}
        service={service}
        namespace={namespace}
        onService={(name, ns) => { setService(name); setNamespace(ns); }}
      />
      <Card className="c12 op-table">
        <QueryBlock signal="traces" query={query} range={range} requireCluster isEmpty={(d) => d.operations.length === 0} empty={s.operations.empty}>
          {(d) => (
            <OperationsTable
              clusterId={clusterId}
              data={d}
              rows={shownOperations(d.operations, { text, only, service, namespace })}
              params={params}
              range={range}
              withEnv={envGroup === ""}
              sort={sort}
              onSort={setSort}
              onClear={clear}
              first={operation}
            />
          )}
        </QueryBlock>
      </Card>
    </main>
  );
}
