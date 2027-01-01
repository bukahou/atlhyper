"use client";

/** 一条维护时段：名字与什么时候最醒目，其次下一次与盖住哪些；正在进行的整行标出来。从事件点过来的那一条滚到眼前并描边 */
import { useEffect, useRef } from "react";
import type { MaintenanceWindow } from "@/api/maintenance";
import { useI18n } from "@/i18n/context";
import { occurrenceText, scheduleText, scopeText, type Viewer } from "@/lib/maintenance/window-text";
import { fill } from "@/lib/format/template";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { LockedAction } from "@/ui/states/Locked";

export type WindowAction = "edit" | "disable" | "enable" | "delete";

interface Props {
  window: MaintenanceWindow;
  viewer: Viewer;
  focused: boolean;
  /** 演示数据：按钮都锁着 */
  real: boolean;
  onAction: (action: WindowAction, target: MaintenanceWindow) => void;
}

export function WindowRow({ window: w, viewer, focused, real, onAction }: Props) {
  const { t } = useI18n();
  const m = t.ui.maintenance;
  const row = useRef<HTMLLIElement>(null);
  useEffect(() => {
    if (focused) row.current?.scrollIntoView({ block: "center" });
  }, [focused]);
  const occurrence = w.kind === "weekly" ? occurrenceText(w, m, viewer) : null;
  const actions: { action: WindowAction; label: string }[] = [
    { action: "edit", label: m.row.edit },
    ...(w.state === "disabled" ? [{ action: "enable" as const, label: m.row.enable }] : w.state === "ended" ? [] : [{ action: "disable" as const, label: m.row.disable }]),
    { action: "delete", label: t.ui.common.delete },
  ];
  return (
    <li ref={row} className={`mw-row ${w.state}${focused ? " focus" : ""}`}>
      <div className="mw-main">
        <div className="mw-title">
          <b>{w.name}</b>
          {w.state === "active" && <Pill tone="acc" pulse>{m.row.active}</Pill>}
          {w.state === "disabled" && <Tag line>{m.row.disabled}</Tag>}
          {w.state === "ended" && <Tag line>{m.row.ended}</Tag>}
        </div>
        <div className="mw-when">
          <strong>{scheduleText(w, m, viewer)}</strong>
          {w.timeZone && <span>{w.timeZone}</span>}
        </div>
        {occurrence && (
          <p className="mw-next">
            <span>{fill(w.state === "active" ? m.row.current : m.row.next, { when: occurrence.when })}</span>
            {occurrence.yours && <span className="mw-yours">{occurrence.yours}</span>}
          </p>
        )}
        <p>{fill(m.row.covers, { scope: scopeText(w, m) })}</p>
      </div>
      <div className="mw-ops">
        {actions.map(({ action, label }) =>
          real ? <Btn key={action} small onClick={() => onAction(action, w)}>{label}</Btn> : <LockedAction key={action} need="notify.manage">{label}</LockedAction>,
        )}
      </div>
    </li>
  );
}
