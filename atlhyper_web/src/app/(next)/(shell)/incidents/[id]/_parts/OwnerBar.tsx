"use client";

/**
 * 处理人：谁在处理（没人认领时写「没人认领」，恢复了的写按方案恢复或自己恢复的）；进行中的事件可以「我来处理」「转交」「放手」（要 incident.manage）。
 * 转交时从后端给的「能接手的人」里选（不含自己），可留言；已经是自己在处理时不再给「我来处理」。
 * 转交只是指派（后端给 owner.awaiting）：写「已指派给某人，等待接手」，被指派的人点「我来处理」才算接手。
 * 三个操作都带上页面看到的处理人版本（后端给的 ownerVersion）；期间别人改过处理人时后端回 owner_changed，按码提示并刷新到最新。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { Incident, IncidentOwner } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { assignableQuery, incidentOwnerMutation } from "@/queries/aiops";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { Icon } from "@/ui/primitives/icons";
import { LockedAction } from "@/ui/states/Locked";
import { durationLabel } from "@/ui/incidents/format";
import { recoveredText } from "@/ui/incidents/owner-text";

export function OwnerBar({
  incidentId,
  owner,
  ownerStatus,
  planRecovery,
  active,
  waitingSeconds,
  ownerVersion,
}: {
  incidentId: string;
  owner?: IncidentOwner | null;
  ownerStatus?: Incident["ownerStatus"];
  planRecovery?: Incident["planRecovery"];
  active: boolean;
  waitingSeconds?: number | null;
  /** 处理人版本（后端给）；旧版主控不给时按 0 提交，对不上由后端回冲突 */
  ownerVersion?: number;
}) {
  const { t } = useI18n();
  const s = t.ui.incidents.owner;
  const can = useCan();
  const now = useNow(60_000);
  const manage = can("incident.manage");
  const m = useMutation(incidentOwnerMutation(incidentId));
  const [handing, setHanding] = useState(false);
  const [to, setTo] = useState("");
  const [note, setNote] = useState("");
  const people = useQuery(assignableQuery(manage && handing));
  const seen = ownerVersion ?? 0;
  const fail = (e: unknown) => {
    const code = isAxiosError(e) ? e.response?.data?.code : undefined;
    toast.error((typeof code === "string" && s.errors[code]) || s.failed);
  };
  return (
    <div className="owner-bar c12">
      <Icon name="user" />
      <span className="mut2">{s.label}</span>
      <b>{owner ? fill(owner.awaiting ? s.awaiting : s.current, { name: owner.name || s.someone, time: shortDateTime(owner.claimedAt, now) }) : recoveredText(ownerStatus, planRecovery, s)}</b>
      {!owner && waitingSeconds != null && <span className="hot">{fill(s.waiting, { d: durationLabel(waitingSeconds, t.ui.incidents.duration) })}</span>}
      {/* 只有进行中的事件能认领、转交、放手；关闭后处理人保留。没有 incident.manage 时显示带锁的按钮 */}
      {active && manage && (
        <span className="row wrap owner-acts">
          {/* 已经是自己在处理时不再给「我来处理」（后端按请求填 owner.mine）；转交给自己、还在等接手时要点它才算接手 */}
          {!(owner?.mine && !owner.awaiting) && (
            <Btn small variant={!owner || (owner.mine && owner.awaiting) ? "primary" : ""} disabled={m.isPending} onClick={() => m.mutate({ kind: "claim", ownerVersion: seen }, { onSuccess: () => toast(s.claimed), onError: fail })}>{s.claim}</Btn>
          )}
          <Btn small disabled={m.isPending} onClick={() => setHanding(true)}>{s.handoff}</Btn>
          {owner && <Btn small disabled={m.isPending} onClick={() => m.mutate({ kind: "release", ownerVersion: seen }, { onSuccess: () => toast(s.released), onError: fail })}>{s.release}</Btn>}
        </span>
      )}
      {active && !manage && (
        <span className="row wrap owner-acts">
          <LockedAction need="incident.manage">{s.claim}</LockedAction>
          <LockedAction need="incident.manage">{s.handoff}</LockedAction>
        </span>
      )}
      {handing && (
        <Modal
          title={s.handoffTitle}
          onClose={() => setHanding(false)}
          footer={
            <ModalActions
              onCancel={() => setHanding(false)}
              confirm={s.handoff}
              pending={m.isPending}
              disabled={to === ""}
              onConfirm={() =>
                m.mutate(
                  { kind: "handoff", toUserId: Number(to), note: note.trim(), ownerVersion: seen },
                  {
                    onSuccess: () => {
                      toast(s.handedOff);
                      setHanding(false);
                    },
                    onError: fail,
                  },
                )
              }
            />
          }
        >
          <Field label={s.handoffTo}>
            <select className="input" value={to} onChange={(e) => setTo(e.target.value)} aria-label={s.handoffTo}>
              <option value="">{s.handoffPick}</option>
              {(people.data ?? []).map((p) => (
                <option key={p.id} value={String(p.id)}>
                  {p.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label={s.handoffNote}>
            <textarea className="input" rows={3} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} aria-label={s.handoffNote} />
          </Field>
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </Modal>
      )}
    </div>
  );
}
