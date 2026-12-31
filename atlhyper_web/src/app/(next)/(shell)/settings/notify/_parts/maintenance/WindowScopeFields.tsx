"use client";

/** 表单里「盖住哪些」：默认全部，写成一句话；要限定时再展开集群、命名空间、对象三项 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { scopeText } from "@/lib/maintenance/window-text";
import type { MaintenanceDraft } from "@/lib/maintenance/window-form";
import { notFetched } from "@/lib/view-error";
import { clusterListQuery } from "@/queries/session";
import { Btn } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { FormGroup } from "./FormGroup";

const EVERYTHING = { clusterId: "", namespace: "", subject: "" };

export function WindowScopeFields({ draft, onChange }: { draft: MaintenanceDraft; onChange: (change: Partial<MaintenanceDraft>) => void }) {
  const { t } = useI18n();
  const m = t.ui.maintenance;
  const n = t.notifications.silences;
  const limited = draft.clusterId !== "" || draft.namespace.trim() !== "" || draft.subject.trim() !== "";
  const [open, setOpen] = useState(limited);
  const list = useQuery(clusterListQuery());
  const listed = (list.data ?? []).map((c) => c.clusterId);
  // 已经存下的集群不在列表里（下线了）时也要列出来，否则一保存就换成了别的
  const clusters = draft.clusterId === "" || listed.includes(draft.clusterId) ? listed : [draft.clusterId, ...listed];
  const toggle = () => {
    if (open) onChange(EVERYTHING);
    setOpen(!open);
  };
  return (
    <>
      <FormGroup label={m.form.scope}>
        <div className="mw-scope">
          <b>{scopeText({ clusterId: draft.clusterId, namespace: draft.namespace.trim(), subject: draft.subject.trim() }, m)}</b>
          <Btn small onClick={toggle}>{open ? m.form.widen : m.form.narrow}</Btn>
        </div>
      </FormGroup>
      {open && (
        <div className="mw-narrow">
          <div className="pform">
            <Field label={n.cluster}>
              <select className="input" value={draft.clusterId} onChange={(e) => onChange({ clusterId: e.target.value })}>
                <option value="">{n.allClusters}</option>
                {clusters.map((id) => <option key={id} value={id}>{id}</option>)}
              </select>
              {notFetched(list) && <LoadFailed query={list} line what={t.ui.states.connection.clusterUnknown} />}
            </Field>
            <Field label={n.namespace}>
              <input className="input" value={draft.namespace} placeholder={n.namespacePlaceholder} onChange={(e) => onChange({ namespace: e.target.value })} />
            </Field>
          </div>
          <Field label={n.subject} hint={n.subjectHint}>
            <input className="input mono" value={draft.subject} placeholder={n.subjectPlaceholder} onChange={(e) => onChange({ subject: e.target.value })} />
          </Field>
        </div>
      )}
      {!limited && <Note icon="info">{m.form.allNote}</Note>}
    </>
  );
}
