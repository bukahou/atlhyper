"use client";

/**
 * 谁进得来：待批准的人与预先批准的邮箱两栏，和它们的弹窗。
 * 批准、预先批准成管理员要先确认是本人（guard，由页面给）；要离开这一页去确认的，回来接着做（resumed）。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { admissionFailure } from "@/lib/admission-input";
import { MOCK_ADMISSIONS } from "@/mock/users";
import {
  admissionsQuery, approveApplicantMutation, deleteApplicantMutation, preapproveEmailMutation, rejectApplicantMutation, removePreapprovedEmailMutation,
  type Admissions, type ApplicantView, type PreapprovalAdded,
} from "@/queries/admissions";
import type { Reauth } from "@/ui/account/useReauth";
import { fill } from "@/ui/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ApplicantsCard } from "./ApplicantsCard";
import { ApproveModal } from "./ApproveModal";
import { PreapprovedCard } from "./PreapprovedCard";
import { PreapproveModal, type PreapproveDraft } from "./PreapproveModal";

/** 前两种能留下来、回来接着做 */
export type AdmissionDialog =
  | { kind: "approve"; applicant: ApplicantView; seen: "waiting" | "rejected"; role: number }
  | { kind: "preapprove"; draft: PreapproveDraft }
  | { kind: "reject"; applicant: ApplicantView }
  | { kind: "deleteApplicant"; applicant: ApplicantView }
  | { kind: "unlist"; email: string };

/** 离开去确认身份之前留下的弹窗；不是这里认得的样子时为 null */
export function resumedAdmission(doing: unknown): AdmissionDialog | null {
  const kind = (doing as { kind?: unknown } | null)?.kind;
  return kind === "approve" || kind === "preapprove" ? (doing as AdmissionDialog) : null;
}

export function AdmissionSection({ real, guard, resumed }: { real: boolean; guard: Reauth["guard"]; resumed: AdmissionDialog | null }) {
  const admissions = useQuery(admissionsQuery(real));
  const [dialog, setDialog] = useState<AdmissionDialog | null>(resumed);
  const cards = (d: Admissions) => (
    <>
      <ApplicantsCard
        admissions={d}
        real={real}
        onApprove={(applicant, seen) => setDialog({ kind: "approve", applicant, seen, role: d.defaultRole })}
        onReject={(applicant) => setDialog({ kind: "reject", applicant })}
        onDelete={(applicant) => setDialog({ kind: "deleteApplicant", applicant })}
      />
      <PreapprovedCard emails={d.preapproved} real={real} onAdd={() => setDialog({ kind: "preapprove", draft: { email: "", role: d.defaultRole } })} onRemove={(email) => setDialog({ kind: "unlist", email })} />
      {real && dialog && <AdmissionDialogs dialog={dialog} roles={d.assignableRoles} guard={guard} onClose={() => setDialog(null)} />}
    </>
  );
  return real ? <QueryBlock query={admissions}>{cards}</QueryBlock> : cards(MOCK_ADMISSIONS);
}

function AdmissionDialogs({ dialog, roles, guard, onClose }: { dialog: AdmissionDialog; roles: number[]; guard: Reauth["guard"]; onClose: () => void }) {
  const { t } = useI18n();
  const a = t.ui.members.admissions;
  const p = t.ui.members.preapproved;
  const approve = useMutation(approveApplicantMutation());
  const reject = useMutation(rejectApplicantMutation());
  const remove = useMutation(deleteApplicantMutation());
  const preapprove = useMutation(preapproveEmailMutation());
  const unlist = useMutation(removePreapprovedEmailMutation());
  const [added, setAdded] = useState<PreapprovalAdded | null>(null);

  const done = (text: string) => () => {
    toast(text);
    onClose();
  };
  /** 没成：别人刚处理过的，列表已经在重取，关掉弹窗让他重新看 */
  const fail = (e: unknown) => {
    const { kind, name } = admissionFailure(e);
    toast(`${t.ui.common.failedPrefix}${fill(p.failures[kind], { name })}`);
    if (kind === "changed" || kind === "emailGone") onClose();
  };
  const note = <p className="sm mut">{t.ui.common.auditNote}</p>;

  switch (dialog.kind) {
    case "approve": {
      const { applicant, seen } = dialog;
      const give = (role: number) =>
        void guard(() => approve.mutateAsync({ userId: applicant.id, seen, role }), { ...dialog, role } satisfies AdmissionDialog)
          .then((did) => did && done(a.approved)())
          .catch(fail);
      return <ApproveModal applicant={applicant} role={dialog.role} roles={roles} pending={approve.isPending} onApprove={give} onClose={onClose} />;
    }
    case "preapprove": {
      const add = (draft: PreapproveDraft) => {
        const action = async () => {
          const result = await preapprove.mutateAsync(draft);
          if (result.effect === "newcomer" && !result.outsideAllowList) done(p.added)();
          else setAdded(result); // 库里已经有用这个邮箱的人，或配置挡着他：弹窗换成说明
        };
        void guard(action, { kind: "preapprove", draft } satisfies AdmissionDialog).catch(() => {}); // 没加成的原因写在弹窗里
      };
      return <PreapproveModal initial={dialog.draft} roles={roles} pending={preapprove.isPending} error={preapprove.error} added={added} onAdd={add} onClose={onClose} />;
    }
    case "reject":
      return (
        <ConfirmModal title={fill(a.rejectTitle, { name: dialog.applicant.name })} confirm={a.reject} pending={reject.isPending} onClose={onClose} onConfirm={() => reject.mutate(dialog.applicant.id, { onSuccess: done(a.rejected), onError: fail })}>
          <p className="sm mut">{a.rejectBody}</p>
          {note}
        </ConfirmModal>
      );
    case "deleteApplicant":
      return (
        <ConfirmModal danger title={fill(a.deleteTitle, { name: dialog.applicant.name })} confirm={t.ui.common.delete} pending={remove.isPending} onClose={onClose} onConfirm={() => remove.mutate(dialog.applicant.id, { onSuccess: done(a.deleted), onError: fail })}>
          <p className="sm mut">{a.deleteBody}</p>
          {note}
        </ConfirmModal>
      );
    case "unlist":
      return (
        <ConfirmModal title={p.removeTitle} confirm={p.remove} pending={unlist.isPending} onClose={onClose} onConfirm={() => unlist.mutate(dialog.email, { onSuccess: done(p.removed), onError: fail })}>
          <p className="sm mut">{fill(p.removeBody, { email: dialog.email })}</p>
          {note}
        </ConfirmModal>
      );
  }
}
