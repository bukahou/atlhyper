"use client";

/** 说到「改收什么」的地方直接放的按钮，打开同一个小窗；没有权限的人不放，说清要谁来改 */
import { useState } from "react";
import type { Machine } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { Btn } from "@/ui/primitives/basic";
import { CollectModal } from "./CollectModal";

export function ChangeCollect({ machine }: { machine: Machine }) {
  const { t } = useI18n();
  const s = t.ui.machines.collect;
  const canManage = useCan()("clusters.manage");
  const { clusterId } = useCurrentCluster();
  const [open, setOpen] = useState(false);
  if (!canManage) return <span className="sm mut">{s.askAdmin}</span>;
  return (
    <>
      <Btn small onClick={() => setOpen(true)}>{s.menu}</Btn>
      {open && <CollectModal machine={machine} clusterId={clusterId} onClose={() => setOpen(false)} />}
    </>
  );
}

/** 没有选要收的：一句话，后面跟着按钮 */
export function NotCollected({ machine, children }: { machine: Machine; children: string }) {
  return (
    <span className="row wrap">
      <span className="sm mut">{children}</span>
      <ChangeCollect machine={machine} />
    </span>
  );
}
