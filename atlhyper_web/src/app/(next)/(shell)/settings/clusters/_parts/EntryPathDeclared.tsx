"use client";

/** 入口路径下半：声明的、网关之前的共用组件。可加（弹窗）、可删（确认）；没有权限（演示数据）时只读 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { EntryComponent, EntryPathView } from "@/api/entry-path";
import { useI18n } from "@/i18n/context";
import { removeEntryComponentMutation } from "@/queries/entry-path";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Btn } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";
import { EntryComponentModal } from "./EntryComponentModal";

export function EntryPathDeclared({ view, clusterId, real }: { view: EntryPathView; clusterId: string; real: boolean }) {
  const { t } = useI18n();
  const e = t.ui.clusters.entryPath;
  const now = useNow(60_000);
  const remove = useMutation(removeEntryComponentMutation());
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<EntryComponent | null>(null);
  const full = view.declared.length >= view.options.maxItems;
  const addButton = !real ? (
    <LockedAction need="clusters.manage">{e.add}</LockedAction>
  ) : (
    <Btn small icon="plus" disabled={full} onClick={() => setAdding(true)}>
      {e.add}
    </Btn>
  );
  return (
    <div className="entry-part">
      <div className="row">
        <p className="sm">
          <b>{e.declaredTitle}</b>
        </p>
        <span className="end xs mut2">{fill(e.declaredCount, { n: view.declared.length, max: view.options.maxItems })}</span>
      </div>
      <p className="xs mut2">{e.declaredHint}</p>
      {view.declared.length === 0 && <p className="sm mut">{e.declaredEmpty}</p>}
      {view.declared.map((d) => (
        <div key={d.id} className="row">
          <span>
            <span className="mono sm">{`${d.kind} ${d.namespace}/${d.name}`}</span>
            {d.note && <span className="sm mut"> · {d.note}</span>}
            <span className="xs mut2"> · {fill(e.by, { by: d.createdBy || "—", at: shortDateTime(d.createdAt, now) })}</span>
          </span>
          <span className="end">
            {real ? (
              <Btn small variant="ghost" onClick={() => setRemoving(d)}>
                {e.remove}
              </Btn>
            ) : (
              <LockedAction need="clusters.manage">{e.remove}</LockedAction>
            )}
          </span>
        </div>
      ))}
      <div className="row">{addButton}</div>
      {adding && <EntryComponentModal view={view} clusterId={clusterId} onClose={() => setAdding(false)} />}
      {removing && (
        <ConfirmModal
          danger
          title={e.removeConfirmTitle}
          confirm={e.remove}
          pending={remove.isPending}
          onClose={() => setRemoving(null)}
          onConfirm={() =>
            remove.mutate(
              { clusterId, id: removing.id },
              {
                onSuccess: () => {
                  toast(e.removed);
                  setRemoving(null);
                },
                onError: () => toast(e.failed),
              },
            )
          }
        >
          <p className="sm mut">{fill(e.removeConfirm, { name: `${removing.namespace}/${removing.name}` })}</p>
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
    </div>
  );
}
