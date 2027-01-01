"use client";

/** 看哪里的日志：集群里的应用，还是外面的哪台机器。一台外面的机器都没有时不占地方 */
import { useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { notFetched } from "@/lib/view-error";
import { machinesQuery } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { LoadFailed } from "@/ui/states/LoadFailed";

export function LogsOf({ machine }: { machine: string }) {
  const { t } = useI18n();
  const s = t.ui.machines.logs.of;
  const router = useRouter();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(machinesQuery(clusterId));
  if (notFetched(query)) return <LoadFailed line query={query} what={s.failed} />;
  const list = query.data?.machines ?? [];
  if (list.length === 0 && machine === "") return null;
  const names = list.map((m) => m.name);
  return (
    <select className="input" value={machine} aria-label={s.label} onChange={(e) => router.replace(e.target.value ? paths.machineLogs(e.target.value) : paths.logs())}>
      <option value="">{s.cluster}</option>
      {(machine !== "" && !names.includes(machine) ? [machine, ...names] : names).map((name) => <option key={name} value={name}>{fill(s.machine, { name })}</option>)}
    </select>
  );
}
