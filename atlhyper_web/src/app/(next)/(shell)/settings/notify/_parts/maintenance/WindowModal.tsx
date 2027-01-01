"use client";

/** 新建 / 修改维护时段。底部一直有一句话写这样设之后是什么；填得不对的写在那一项下面（点过保存之后才出） */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { MaintenanceWindow } from "@/api/maintenance";
import { useI18n } from "@/i18n/context";
import { maintenanceFailureText } from "@/lib/maintenance/failure";
import { draftFromWindow, draftProblems, exampleDraft, newWindowDraft, previewText, requestFromDraft, type MaintenanceDraft, type MaintenanceField } from "@/lib/maintenance/window-form";
import { maintenanceWindowsQuery, saveMaintenanceWindowMutation } from "@/queries/maintenance";
import { fill } from "@/lib/format/template";
import { deviceTimeZone } from "@/lib/format/time";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Seg } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { FormGroup } from "./FormGroup";
import { WindowScopeFields } from "./WindowScopeFields";
import { WindowTimeFields } from "./WindowTimeFields";

/** 从哪里开始填：空表、空状态里的例子，或改已有的一条 */
export type WindowSeed = "blank" | "example" | MaintenanceWindow;

export function WindowModal({ seed, onClose }: { seed: WindowSeed; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.maintenance;
  const editing = typeof seed === "object" ? seed : null;
  const [draft, setDraft] = useState<MaintenanceDraft>(() => {
    const zone = deviceTimeZone();
    if (editing) return draftFromWindow(editing, zone);
    return seed === "example" ? exampleDraft(zone, m.empty.exampleName) : newWindowDraft(zone);
  });
  const [touched, setTouched] = useState(false);
  const limits = useQuery(maintenanceWindowsQuery(true)).data?.limits;
  const save = useMutation(saveMaintenanceWindowMutation());
  if (!limits) return null;
  const change = (x: Partial<MaintenanceDraft>) => setDraft((d) => ({ ...d, ...x }));
  const now = new Date();
  const problems = draftProblems(draft, limits, now, editing !== null);
  const error = (field: MaintenanceField, max?: number) => {
    const problem = touched ? problems[field] : undefined;
    return problem && fill(m.problems[problem], max === undefined ? {} : { max });
  };
  const preview = previewText(draft, limits, m, t.ui.incidents.duration, now, editing !== null);
  const submit = () => {
    setTouched(true);
    const input = requestFromDraft(draft);
    if (Object.keys(problems).length > 0 || !input) return;
    save.mutate(
      { id: editing?.id ?? null, input },
      {
        onSuccess: () => {
          toast(editing ? m.form.savedToast : m.form.createdToast);
          onClose();
        },
        onError: (e) => toast(`${t.ui.common.failedPrefix}${maintenanceFailureText(e, m.failures, t.notifications.errors, t.ui.join.paren)}`),
      },
    );
  };
  return (
    <Modal
      title={editing ? m.form.editTitle : m.form.createTitle}
      onClose={onClose}
      footer={
        <>
          <p className={`mw-preview${preview.ok ? " ok" : ""}`} aria-live="polite">
            <Icon name="clock" />
            <span>{preview.text}</span>
          </p>
          <ModalActions onCancel={onClose} onConfirm={submit} confirm={editing ? m.form.save : m.add} pending={save.isPending} />
        </>
      }
    >
      <FormGroup label={m.form.name} error={error("name", limits.maxNameLength)}>
        <input className="input" aria-label={m.form.name} value={draft.name} placeholder={m.form.namePlaceholder} onChange={(e) => change({ name: e.target.value })} />
      </FormGroup>
      <FormGroup label={m.form.kind}>
        <span>
          <Seg label={m.form.kind} value={draft.kind} onChange={(kind) => change({ kind })} options={[{ value: "weekly", label: m.form.kinds.weekly }, { value: "once", label: m.form.kinds.once }]} />
        </span>
      </FormGroup>
      <WindowTimeFields draft={draft} limits={limits} onChange={change} errors={{ weekdays: error("weekdays"), startTime: error("startTime"), startsAt: error("startsAt"), duration: error("duration", limits.maxDurationMinutes) }} />
      <WindowScopeFields draft={draft} onChange={change} />
      <p className="sm mut">{editing && `${m.form.onlyLater} `}{t.ui.common.auditNote}</p>
    </Modal>
  );
}
