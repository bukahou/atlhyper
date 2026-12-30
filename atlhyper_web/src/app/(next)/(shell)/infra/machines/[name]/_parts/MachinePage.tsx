"use client";

/**
 * 一台不在 K8s 里的机器：标题（状态、大小、管理）、没有声音时与有要看的时的一句、与节点同一套的七张图、上面的应用与脚本、最近的错误日志、容器、机器自己的情况、没有声音的时候。
 * 地址里是名字（在一个集群里不重），先从当前集群的列表里认出是哪一台。
 */
import { useParams, useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { machineHistoryQuery, machineQuery, machinesQuery } from "@/queries/machines";
import { fill } from "@/ui/format/template";
import { NodeCharts, useRangeHours } from "@/ui/infra/NodeCharts";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { CollectNotes } from "./CollectNotes";
import { ContainersCard } from "./ContainersCard";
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
  useCrumbs([{ label: t.ui.infra.crumb, href: paths.infra() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const list = useQuery(machinesQuery(clusterId));
  const listed = list.data?.machines.find((m) => m.name === name);
  const id = listed?.id ?? "";
  const detail = useQuery(machineQuery(id));
  const history = useQuery(machineHistoryQuery(id, useRangeHours()));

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
  return (
    <main className="content">
      <MachineHeader machine={machine} clusterId={clusterId} onRemoved={() => router.push(paths.infra())} />
      <MachineLine machine={machine} intake={list.data?.intake ?? "ready"} detail={detail.data} />
      <CollectNotes machine={machine} list={list.data} drop={detail.data?.logDrop} />
      <ProgramNotes machine={machine} list={list.data} />
      <NodeCharts history={history} size={machine} nic={detail.data?.node?.nic} />
      <AppsCard query={detail} />
      <ScriptsCard query={detail} />
      <ErrorLogsCard machine={machine} />
      <ContainersCard query={detail} />
      <MachineAbout query={detail} carried={list.data?.updates.carried ?? ""} />
      <SilencesCard query={detail} />
    </main>
  );
}
