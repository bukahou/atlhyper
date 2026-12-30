"use client";

/** 机器上的 Docker 容器：算出了事的在前（后端排好）；停着却不提醒的写明为什么。没有容器可列时说明是没有收、没有 Docker，还是真的一个都没有 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { MachineContainer, MachineDetail } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { percentText } from "@/ui/format/number";
import { useNow } from "@/ui/hooks/useNow";
import { containersAside, containerState } from "@/ui/machines/container-text";
import { ItemMenu } from "@/ui/machines/ItemMenu";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { Card, CardBody, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { NotCollected } from "@/ui/machines/ChangeCollect";
import { paths } from "@/ui/paths";

export function ContainersCard({ query }: { query: UseQueryResult<MachineDetail> }) {
  const { t } = useI18n();
  const s = t.ui.machines.containers;
  const aside = query.data ? containersAside(query.data.machine, t) : "";
  return (
    <Card id="containers" title={s.title} className="c12" aside={aside ? <span>{aside}</span> : undefined}>
      <QueryBlock query={query}>
        {({ machine: m, containers: list }) => {
          const line = s.line[m.docker];
          return (
            <>
              {m.docker === "gone" && <CardBody><Note tone="warn">{line}</Note></CardBody>}
              {list.length > 0 && <Containers machine={m} list={list} />}
              <CardBody>
                {list.length === 0 && m.docker === "off" && <NotCollected machine={m}>{line}</NotCollected>}
                {list.length === 0 && m.docker !== "gone" && m.docker !== "off" && <p className="sm mut">{line || s.empty}</p>}
                {list.length > 0 && <p className="sm mut">{s.hint}</p>}
              </CardBody>
            </>
          );
        }}
      </QueryBlock>
    </Card>
  );
}

function Containers({ machine: m, list }: { machine: MachineDetail["machine"]; list: MachineContainer[] }) {
  const { t } = useI18n();
  const s = t.ui.machines.containers;
  const none = t.ui.machines.noReading;
  const now = useNow();
  const can = useCan();
  const canManage = can("clusters.manage");
  return (
    <Table
      label={s.title}
      columns={[
        { key: "container", header: s.cols.container, width: "minmax(150px,1.2fr)", wrap: true },
        { key: "image", header: s.cols.image, width: "minmax(150px,1.4fr)", wrap: true },
        { key: "cpu", header: s.cols.cpu, width: "minmax(60px,auto)", align: "right" },
        { key: "memory", header: s.cols.memory, width: "minmax(76px,auto)", align: "right" },
        { key: "restarts", header: s.cols.restarts, width: "minmax(56px,auto)", align: "right" },
        { key: "state", header: s.cols.state, width: "minmax(150px,auto)", align: "right" },
        ...(canManage ? [{ key: "more", header: s.cols.more, width: "40px", align: "right" as const }] : []),
      ]}
      rows={list.map((x) => {
        const state = containerState(x, now, t);
        return {
          key: x.name,
          note: s.why[x.whyQuiet] || undefined,
          cells: {
            container: (
              <span className="row wrap">
                {can("pod.logs.read") ? <UiLink className="mono brk" title={s.openLogs} href={paths.machineLogs(m.name, { source: "container", origin: x.name })}>{x.name}</UiLink> : <span className="mono brk">{x.name}</span>}
                {x.project !== "" && <Tag line>{x.project}</Tag>}
                {x.quiet && <Tag line>{s.quiet}</Tag>}
              </span>
            ),
            image: <span className="mono mut2">{x.image || none}</span>,
            cpu: <span className="num">{x.cpuPct === null ? none : `${percentText(x.cpuPct)}%`}</span>,
            memory: <span className="num">{x.memoryBytes === null ? none : formatBytes(x.memoryBytes, 0)}</span>,
            restarts: <span className="num">{x.state === "running" ? x.restarts : none}</span>,
            state: <Tag tone={state.tone === "ok" ? "" : state.tone}>{state.text}</Tag>,
            more: canManage ? <ItemMenu machineId={m.id} item={{ kind: "container", name: x.name, user: "", quiet: x.quiet }} /> : null,
          },
        };
      })}
    />
  );
}
