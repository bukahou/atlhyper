"use client";

/**
 * 处理人：谁在处理（没人认领时写「没人认领」，恢复了的写按方案恢复或自己恢复的）。
 * 能做的动作（我来处理 / 转交 / 放手，哪个是推荐的、哪个带锁）由后端随详情给（ownerActions），这里照着出按钮。
 * 转交时从后端给的「能接手的人」里选（不含自己），可留言。
 * 转交只是指派（后端给 owner.awaiting）：写「已指派给某人，等待接手」，被指派的人点「我来处理」才算接手。
 * 三个操作都带上页面看到的处理人版本（后端给的 ownerVersion）；期间别人改过处理人时后端回 owner_changed，按码提示并刷新到最新。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { Incident } from "@/api/aiops";
import type { IncidentOwnerAction } from "@/types/incident-view";
import { useI18n } from "@/i18n/context";
import { notFetched } from "@/lib/view-error";
import { assignableQuery, incidentOwnerMutation } from "@/queries/aiops";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { LockedAction } from "@/ui/states/Locked";
import { durationLabel } from "@/lib/incident/format";
import { recoveredText } from "@/ui/incidents/owner-text";

export function OwnerActs({
  incidentId,
  actions,
  ownerVersion,
}: {
  incidentId: string;
  /** 后端给的能做的动作（按顺序出按钮）；没有动作时为空数组 */
  actions: IncidentOwnerAction[];
  /** 处理人版本（后端给）；旧版主控不给时按 0 提交，对不上由后端回冲突 */
  ownerVersion?: number;
}) {
  const { t } = useI18n();
  const s = t.ui.incidents.owner;
  const canHandoff = actions.some((a) => a.kind === "handoff" && !a.locked);
  const m = useMutation(incidentOwnerMutation(incidentId));
  const [handing, setHanding] = useState(false);
  const [to, setTo] = useState("");
  const [note, setNote] = useState("");
  const people = useQuery(assignableQuery(canHandoff && handing));
  const seen = ownerVersion ?? 0;
  const fail = (e: unknown) => {
    const code = isAxiosError(e) ? e.response?.data?.code : undefined;
    toast.error((typeof code === "string" && s.errors[code]) || s.failed);
  };
  return (
    <>
      {/* 关闭后处理人保留、没有动作；没有权限的动作出带锁的按钮 */}
      {actions.length > 0 && (
        <span className="row wrap owner-acts">
          {actions.map((a) => {
            const label = s[a.kind];
            if (a.locked) {
              return a.permission ? (
                <LockedAction key={a.kind} need={a.permission}>
                  {label}
                </LockedAction>
              ) : null;
            }
            const kind = a.kind;
            const onClick =
              kind === "handoff"
                ? () => setHanding(true)
                : () => m.mutate({ kind, ownerVersion: seen }, { onSuccess: () => toast(kind === "claim" ? s.claimed : s.released), onError: fail });
            return (
              <Btn key={a.kind} small variant={a.primary ? "primary" : ""} disabled={m.isPending} onClick={onClick}>
                {label}
              </Btn>
            );
          })}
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
            {notFetched(people) && <LoadFailed query={people} line what={t.ui.states.notFetched.people} />}
          </Field>
          <Field label={s.handoffNote}>
            <textarea className="input" rows={3} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} aria-label={s.handoffNote} />
          </Field>
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </Modal>
      )}
    </>
  );
}

/** 谁在处理：没人认领时写「没人认领」（恢复了的写按方案恢复或自己恢复的），还在等的写通知发出去多久了 */
export function OwnerText({ x }: { x: Pick<Incident, "owner" | "ownerStatus" | "planRecovery" | "waitingSeconds"> }) {
  const { t } = useI18n();
  const s = t.ui.incidents.owner;
  const now = useNow(60_000);
  const { owner } = x;
  return (
    <>
      {owner ? fill(owner.awaiting ? s.awaiting : s.current, { name: owner.name || s.someone, time: shortDateTime(owner.claimedAt, now) }) : recoveredText(x.ownerStatus, x.planRecovery, s)}
      {!owner && x.waitingSeconds != null && <span className="hot if-line">{fill(s.waiting, { d: durationLabel(x.waitingSeconds, t.ui.incidents.duration) })}</span>}
    </>
  );
}
