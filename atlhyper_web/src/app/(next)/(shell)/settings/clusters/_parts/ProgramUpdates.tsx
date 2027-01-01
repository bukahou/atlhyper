"use client";

/** 设置 · 外面的机器：主控带着哪一版 Agent、能不能从网页更新、更新全部、自动更新的开关；正在换的还有几台，停在哪几台 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { MachineList } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { autoUpdateMutation } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { shortDate } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { UpdateAllPrograms } from "@/ui/machines/UpdateProgram";
import { SwitchField } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";

export function ProgramUpdates({ updates: u, clusterId, real }: { updates: MachineList["updates"]; clusterId: string; real: boolean }) {
  const { t } = useI18n();
  const s = t.ui.machines.program;
  const now = useNow();
  const auto = useMutation(autoUpdateMutation());
  if (u.carried === "") return <p className="sm mut">{s.carriedNone}</p>;
  const all = fill(s.updateAll, { n: u.updatable });
  return (
    <>
      <div className="row wrap">
        <span>{u.builtAt ? fill(s.carriedAt, { version: u.carried, date: shortDate(u.builtAt, now) }) : fill(s.carried, { version: u.carried })}</span>
        {u.updatable > 0 && (real ? <UpdateAllPrograms clusterId={clusterId} count={u.updatable} /> : <LockedAction need="clusters.manage">{all}</LockedAction>)}
        <SwitchField on={u.auto} label={s.auto} disabled={!real || auto.isPending} onChange={(enabled) => auto.mutate({ clusterId, enabled }, { onError: () => toast(t.ui.machines.failed) })} />
        <span className="sm mut">{s.autoHint}</span>
      </div>
      {!u.signed && <Note>{s.unsigned}</Note>}
      {u.running > 0 && <Note>{fill(s.running, { n: u.running })}</Note>}
      {u.stoppedBy.length > 0 && u.running === 0 && <Note tone="warn">{fill(s.stopped, { names: u.stoppedBy.join(t.ui.join.list) })}</Note>}
    </>
  );
}
