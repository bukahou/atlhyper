"use client";

/** 要收却没有收到的，都在这里说：改过收什么还没再跑一次命令（管得了的人给出命令），装的时候读不了的各样，与日志写得太多没存下来的；都好时不占地方 */
import type { Machine, MachineDetail, MachineList } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { LogDropNote } from "@/ui/logs/LogDropNote";
import { unreadTexts } from "@/ui/machines/collect-text";
import { RerunCommand } from "@/ui/machines/RerunCommand";
import { fill } from "@/ui/format/template";
import { Card, CardBody, Note } from "@/ui/primitives/layout";

export function CollectNotes({ machine: m, list, drop }: { machine: Machine; list: MachineList | undefined; drop: MachineDetail["logDrop"] | undefined }) {
  const { t } = useI18n();
  const s = t.ui.machines.collect;
  const canManage = useCan()("clusters.manage");
  const unread = unreadTexts(m, t);
  if (!m.outdated && unread.length === 0 && !drop) return null;
  return (
    <Card className="c12">
      <CardBody>
        {m.outdated && (
          <>
            <Note tone="warn">{fill(m.oldInstall ? s.oldInstall : s.outdatedLine, { name: m.name })}</Note>
            {canManage ? <RerunCommand publicUrl={list?.publicUrl ?? ""} /> : <p className="sm mut">{s.askCommand}</p>}
          </>
        )}
        {unread.map((text) => <Note key={text} tone="warn">{text}</Note>)}
        <LogDropNote drop={drop} />
      </CardBody>
    </Card>
  );
}
