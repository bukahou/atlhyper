"use client";

/** 要收却没有收到的，都在这里说：要再跑一次命令的（管得了的人给出命令），刚改过、它还没有换上的，读不了的各样，与日志写得太多没存下来的；都好时不占地方 */
import type { Machine, MachineDetail, MachineList } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { LogDropNote } from "@/ui/logs/LogDropNote";
import { unreadTexts } from "@/ui/machines/collect-text";
import { RerunCommand } from "@/ui/machines/RerunCommand";
import { fill } from "@/lib/format/template";
import { Card, CardBody, Note } from "@/ui/primitives/layout";

export function CollectNotes({ machine: m, list, drop }: { machine: Machine; list: MachineList | undefined; drop: MachineDetail["logDrop"] | undefined }) {
  const { t } = useI18n();
  const s = t.ui.machines.collect;
  const canManage = useCan()("clusters.manage");
  const unread = unreadTexts(m, t);
  if (!m.outdated && !m.switching && !m.officialPrograms && unread.length === 0 && !drop) return null;
  const why = m.oldInstall ? s.oldInstall : m.officialPrograms ? s.outdatedLine : s.permission;
  return (
    <Card className="c12 note-card">
      <CardBody>
        {m.outdated && (
          <>
            <Note tone="warn">{fill(why, { name: m.name })}</Note>
            {canManage ? <RerunCommand machine={m} publicUrl={list?.publicUrl ?? ""} /> : <p className="sm mut">{s.askCommand}</p>}
          </>
        )}
        {m.switching && <Note>{fill(s.switchingLine, { name: m.name })}</Note>}
        {m.officialPrograms && !m.outdated && canManage && (
          <>
            <Note>{fill(s.officialPrograms, { name: m.name })}</Note>
            <RerunCommand machine={m} publicUrl={list?.publicUrl ?? ""} />
          </>
        )}
        {unread.map((text) => <Note key={text} tone="warn">{text}</Note>)}
        <LogDropNote drop={drop} />
      </CardBody>
    </Card>
  );
}
