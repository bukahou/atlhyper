"use client";

/**
 * 已连接的程序：什么时候允许的、最近来过没有、断开。列的是允许过的，不等于它现在正连着。
 * 没断干净时它可能已经不在列表里了：那一行留在原处，写明原因，再断开一次的按钮也在那里
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { disconnectProgramMutation, ownProgramsQuery, type ConnectedProgram } from "@/queries/programs";
import { fill } from "@/lib/format/template";
import { ago, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Empty, Note } from "@/ui/primitives/layout";
import { LoadingLines } from "@/ui/states/LoadingLines";

export function ProgramsCard({ userId }: { userId: number }) {
  const { t } = useI18n();
  const l = t.ui.programs.list;
  const query = useQuery(ownProgramsQuery(userId));
  const [kept, setKept] = useState<ConnectedProgram[]>([]);
  const listed = query.data?.programs ?? [];
  const rows = [...kept.filter((k) => !listed.some((p) => p.id === k.id)), ...listed];
  const settle = (program: ConnectedProgram, cut: boolean) => setKept((prev) => [...prev.filter((k) => k.id !== program.id), ...(cut ? [] : [program])]);
  return (
    <Card className="c12" title={l.title} aside={<span>{l.aside}</span>}>
      {query.isPending && <LoadingLines lines={2} />}
      <CardBody>
        {query.isError && <Note tone="warn">{l.loadFailed}</Note>}
        {query.data && rows.length === 0 && <Empty>{l.empty}</Empty>}
        {rows.map((p) => (
          <ProgramRow key={p.id} program={p} kept={kept.some((k) => k.id === p.id)} onSettled={(cut) => settle(p, cut)} />
        ))}
      </CardBody>
    </Card>
  );
}

function ProgramRow({ program, kept, onSettled }: { program: ConnectedProgram; kept: boolean; onSettled: (cut: boolean) => void }) {
  const { t } = useI18n();
  const l = t.ui.programs.list;
  const now = useNow(60_000);
  const disconnect = useMutation(disconnectProgramMutation());
  const cut = () =>
    disconnect.mutate(program.id, {
      onSuccess: () => {
        toast(l.disconnected);
        onSettled(true);
      },
      onError: () => onSettled(false),
    });
  return (
    <div className="program">
      <div className="row wrap">
        <span className="stack grow">
          <b className="mono">{program.host}</b>
          {program.claimedName && <span className="sm mut2">{fill(t.ui.programs.claimed, { name: program.claimedName })}</span>}
          <span className="sm mut">
            {fill(l.allowedAt, { time: shortDateTime(program.connectedAt, now) })}
            {" · "}
            {program.lastUsedAt ? fill(l.usedAt, { time: ago(program.lastUsedAt, now, t.ui.time.ago) }) : l.neverUsed}
          </span>
        </span>
        <Btn small variant={kept ? "primary" : ""} disabled={disconnect.isPending} onClick={cut}>
          {disconnect.isPending ? t.ui.common.working : kept ? l.again : l.disconnect}
        </Btn>
      </div>
      {kept && <Note tone="warn" icon="alert">{l.kept}</Note>}
    </div>
  );
}
