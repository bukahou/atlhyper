"use client";

/**
 * 一台不在 K8s 里的机器：标题（状态、大小、管理）、没有声音时与有要看的时的一句、与节点同一套的一排仪表与面积图、谁在用、上面的应用与脚本、最近的错误日志、容器、机器自己的情况、没有声音的时候。
 * 地址里是名字（在一个集群里不重），先从当前集群的列表里认出是哪一台。
 */
import { useParams, useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { machineProgramsQuery } from "@/queries/machine-programs";
import { machineHistoryQuery, machineQuery, machinesQuery } from "@/queries/machines";
import { fill } from "@/ui/format/template";
import { SharedMoment } from "@/ui/charts/shared-moment";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { toPoints } from "@/ui/infra/chart-series";
import { MachineCharts, rangeHours } from "@/ui/infra/MachineCharts";
import { MachineDisks } from "@/ui/infra/MachineDisks";
import { MachineGauges } from "@/ui/infra/MachineGauges";
import { programsSpan } from "@/ui/infra/usage/usage-view";
import { WhoUses } from "@/ui/infra/usage/WhoUses";
import { unreadTexts } from "@/ui/machines/collect-text";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { CollectNotes } from "./CollectNotes";
import { ContainersCard } from "./ContainersCard";
import { emptyParts, EmptyParts } from "./EmptyParts";
import { ErrorLogsCard } from "./ErrorLogsCard";
import { MachineAbout } from "./MachineAbout";
import { MachineHeader } from "./MachineHeader";
import { MachineLine } from "./MachineLine";
import { ProgramNotes } from "./ProgramNotes";
import { ScriptsCard } from "./ScriptsCard";
import { SilencesCard } from "./SilencesCard";
import { AppsCard } from "./AppsCard";

export function MachinePage() {
  const { t } = useI18n();
  const s = t.ui.machines;
  const router = useRouter();
  const name = decodeURIComponent(useParams<{ name: string }>().name ?? "");
  useCrumbs([{ label: t.ui.shell.nav.infra, href: paths.infra() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const list = useQuery(machinesQuery(clusterId));
  const listed = list.data?.machines.find((m) => m.name === name);
  const id = listed?.id ?? "";
  const [range] = useUiRange();
  const hours = rangeHours(range);
  const detail = useQuery(machineQuery(id));
  const history = useQuery(machineHistoryQuery(id, hours));
  const programs = useQuery(machineProgramsQuery(id, programsSpan(range, hours), useCan()("programs.read")));

  if (!listed) {
    return (
      <main className="content">
        <Card className="c12">
          <QueryBlock query={list} requireCluster>
            {() => <Empty>{fill(s.page.notFound, { name })}</Empty>}
          </QueryBlock>
          <div className="card-bd">
            <Btn small href={paths.infra()}>{s.page.back}</Btn>
          </div>
        </Card>
      </main>
    );
  }
  const machine = detail.data?.machine ?? listed;
  const neverSilent = detail.data?.silences.length === 0;
  const empty = detail.data && emptyParts(detail.data);
  return (
    <main className="content">
      <MachineHeader machine={machine} clusterId={clusterId} onRemoved={() => router.push(paths.infra())} />
      <MachineLine machine={machine} intake={list.data?.intake ?? "ready"} detail={detail.data} />
      <CollectNotes machine={machine} list={list.data} drop={detail.data?.logDrop} />
      <ProgramNotes machine={machine} list={list.data} />
      {detail.data?.gauges && <MachineGauges gauges={detail.data.gauges} points={(key) => toPoints(history.data?.series[key])} nic={detail.data.node?.nic} />}
      <MachineDisks volumes={detail.data?.node?.volumes} />
      <SharedMoment hold>
        <MachineCharts history={history} absent={detail.data?.gauges?.absent} lacks={machine.lacks.measures} />
        {machine.state !== "waiting" && <WhoUses query={programs} />}
      </SharedMoment>
      {!empty?.apps && <AppsCard query={detail} />}
      {!empty?.scripts && <ScriptsCard query={detail} />}
      <ErrorLogsCard machine={machine} />
      {!empty?.containers && <ContainersCard query={detail} />}
      {detail.data && <EmptyParts detail={detail.data} dockerSaid={unreadTexts(machine, t, "docker").length > 0} />}
      <MachineAbout query={detail} carried={list.data?.updates.carried ?? ""} wide={neverSilent} />
      {!neverSilent && <SilencesCard query={detail} />}
    </main>
  );
}
