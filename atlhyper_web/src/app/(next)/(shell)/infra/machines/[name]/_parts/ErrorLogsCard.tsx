"use client";

/** 最近的几条错误日志（系统日志、容器的、文件里的），与去日志页。要 pod.logs.read；每看一次都记审计，所以不自动刷新 */
import { useQuery } from "@tanstack/react-query";
import type { Machine } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { machineErrorLogsQuery } from "@/queries/machines";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { MachineLogRows } from "@/ui/logs/MachineLogRows";
import { paths } from "@/lib/paths";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { NotCollected } from "@/ui/machines/ChangeCollect";

export function ErrorLogsCard({ machine: m }: { machine: Machine }) {
  const { t } = useI18n();
  const s = t.ui.machines.logs.recent;
  const canRead = useCan()("pod.logs.read");
  const ready = useSessionReady();
  const query = useQuery(machineErrorLogsQuery(m.id, ready && canRead));
  const collected = m.collect.logs !== "off" || m.collect.files.length > 0 || m.docker === "ok";
  return (
    <Card id="logs" title={s.title} className="c12" aside={<span className="row wrap">{query.data && query.data.total > 0 && fill(s.count, { n: grouped(query.data.total) })}<Btn small href={paths.machineLogs(m.name)}>{s.all}</Btn></span>}>
      {ready && !canRead ? (
        <div className="card-bd"><Locked need="pod.logs.read" /></div>
      ) : (
        <QueryBlock signal="logs" query={query} isEmpty={(d) => d.logs.length === 0} empty={collected ? s.empty : <NotCollected machine={m}>{s.off}</NotCollected>}>
          {(d) => <MachineLogRows rows={d.logs} withDate />}
        </QueryBlock>
      )}
    </Card>
  );
}
