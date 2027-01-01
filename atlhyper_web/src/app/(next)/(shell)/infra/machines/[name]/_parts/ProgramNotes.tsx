"use client";

/** 机器上的 Agent 没有换成的为什么，与有新的、却要到机器上跑命令的：命令给管得了的人。上面已经叫人再跑一次命令的（CollectNotes）不重复给 */
import type { Machine, MachineList } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { ago } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { failedStill } from "@/ui/machines/program-text";
import { RerunCommand } from "@/ui/machines/RerunCommand";
import { Card, CardBody, Note } from "@/ui/primitives/layout";

export function ProgramNotes({ machine: m, list }: { machine: Machine; list: MachineList | undefined }) {
  const { t } = useI18n();
  const s = t.ui.machines.program;
  const now = useNow();
  const canManage = useCan()("clusters.manage");
  const failed = failedStill(m.program);
  const byCommand = m.program.state === "by_command" && !m.outdated && !m.officialPrograms;
  if (!failed && !byCommand) return null;
  return (
    <Card className="c12 note-card">
      <CardBody>
        {failed && <Note tone="warn">{fill(s.failedLine, { version: failed.version, from: failed.from, reason: s.reason[failed.reason], ago: ago(failed.phaseAt, now, t.ui.time.ago) })}</Note>}
        {byCommand && (
          <>
            <Note>{fill(s.why[m.program.why], { name: m.name, version: list?.updates.carried ?? "" })}</Note>
            {canManage ? <RerunCommand machine={m} publicUrl={list?.publicUrl ?? ""} /> : <p className="sm mut">{s.askCommand}</p>}
          </>
        )}
      </CardBody>
    </Card>
  );
}
