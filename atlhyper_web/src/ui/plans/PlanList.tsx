"use client";

/**
 * 方案列表（事件的「下一步」与容量页共用）：每个方案一行——改动、理由、怎么算达标（后端给的条件逐条写成话）、
 * 四步进度（方案已生成 → 等你批准 → 执行 → 执行后 / 滚动完成后盯 N 分钟），结束后写结果。批准并执行、只要方案要 cluster.operate（没有时上锁）；批准前弹窗说清会做什么、怎么算达标、没达标会怎样。
 * 抓剖析的方案（只读）：三步（已生成 → 等你批准 → 抓取），不写达标条件，写会连哪个 Pod 抓、抓到了什么（PlanCapture）。
 * 批准了也不会执行的（后端给 manualEdit：归 Argo CD 管的去 git 里改，归 HPA 管的去改 HPA）：状态与进度写要去哪里改，不给批准按钮，
 * 也不写达标条件与自动执行缺的几项——AtlHyper 不执行、不观察。
 * 等人批准的，按钮紧跟在「改什么、为什么」后面，依据与影响往下看（批准前的弹窗里照样逐条写）。
 * 自动执行要的几项（后端按码给）：待批准时写现在缺的（AtlHyper 不会自己执行，人批准照常执行），批准后写批准时缺的。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { approvePlanMutation, keepPlanMutation, withdrawPlanMutation } from "@/queries/plans";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { changeText } from "@/ui/incidents/plan-text";
import { criteriaLines, criteriaNotes, planUnmet, unmetText, watchText } from "./criteria-text";
import { PlanArgo } from "./PlanArgo";
import { hpaLead } from "./hpa-text";
import { CaptureResult, CaptureWhat } from "./PlanCapture";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { PlanFacts } from "./PlanFacts";
import { PlanImpact } from "./PlanImpact";
import { afterRollbackText, confirmRevertText, planNote, receiptNotes, recoveredAfterTakenText } from "./plan-note";
import { planGapsNote } from "./gaps-text";
import { planFailureText as failureText } from "./failure-text";
import { planAnchor } from "./plan-anchor";
import { PreviousUnverified } from "./PreviousUnverified";
import { VerifyAction, VerifyWhy } from "./PlanVerify";
import { verificationText } from "./plan-note";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import type { Tone } from "@/types/tone";
import { Btn, Tag } from "@/ui/primitives/basic";
import { LockedAction, NeedText } from "@/ui/states/Locked";

const STATUS_TONE: Record<string, Tone> = { succeeded: "ok", failed: "crit", rollback_failed: "crit", rolled_back: "warn", rolling_back: "warn", watching: "", executing: "" };
// 四步进度里走到了第几步（0 起）；结束的状态走完
const STEP_OF: Record<string, number> = { proposed: 1, executing: 2, watching: 3 };
const CAPTURE_STEP_OF: Record<string, number> = { proposed: 1, executing: 2 };
// 没有执行就结束的：不写达标条件与进度
const NOT_EXECUTED = new Set(["kept", "expired", "withdrawn"]);

export function PlanList({ plans }: { plans: ActionPlan[] }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans;
  const can = useCan();
  const now = useNow(60_000);
  const approve = useMutation(approvePlanMutation());
  const keep = useMutation(keepPlanMutation());
  const withdraw = useMutation(withdrawPlanMutation());
  const [confirming, setConfirming] = useState<ActionPlan | null>(null);
  const operate = can("cluster.operate");
  const phrase = usePhraseText();
  const kinds = t.ui.profiles.kindShort;

  const row = (p: ActionPlan) => {
    const capture = p.change.kind === "capture_profile";
    const at = capture ? (CAPTURE_STEP_OF[p.status] ?? 3) : (STEP_OF[p.status] ?? 4);
    const manual = p.manualEdit ? s.manual.todo[p.manualEdit] : "";
    const steps = manual ? [s.steps.proposed, manual] : capture ? [s.steps.proposed, s.steps.approve, s.steps.capture] : [s.steps.proposed, s.steps.approve, s.steps.execute, watchText(p, s)];
    const status = manual || (capture && s.captureStatus[p.status]) || s.status[p.status] || p.status;
    const waiting = p.status === "proposed";
    const footer = (
      <div className="row wrap plan-ft">
        {p.createdAt && <span className="mut2">{fill(s.createdAt, { time: shortDateTime(p.createdAt, now) })}</span>}
        {p.approvedAt && <span className="mut2">{p.approvedBy ? fill(s.approvedBy, { who: p.approvedBy, time: shortDateTime(p.approvedAt, now) }) : fill(s.approvedAt, { time: shortDateTime(p.approvedAt, now) })}</span>}
        <VerifyAction plan={p} />
        {p.withdrawable &&
          (operate ? (
            <Btn
              small
              disabled={withdraw.isPending}
              onClick={() =>
                withdraw.mutate(p.id, {
                  onSuccess: () => toast(s.withdrawn),
                  onError: (e) => toast.error(failureText(e, s.errors, s.failed)),
                })
              }
            >
              {s.withdraw}
            </Btn>
          ) : (
            <LockedAction need="cluster.operate">{s.withdraw}</LockedAction>
          ))}
        {p.status === "proposed" &&
          (operate ? (
            <>
              {!manual && (
                <Btn small variant="primary" onClick={() => setConfirming(p)} disabled={approve.isPending}>
                  {s.approve}
                </Btn>
              )}
              <Btn
                small
                disabled={keep.isPending}
                onClick={() =>
                  keep.mutate(p.id, {
                    onSuccess: () => toast(s.kept),
                    onError: (e) => toast.error(failureText(e, s.errors, s.failed)),
                  })
                }
              >
                {s.keep}
              </Btn>
            </>
          ) : (
            <LockedAction need="cluster.operate">{manual ? s.keep : s.approve}</LockedAction>
          ))}
      </div>
    );
    return (
      <div key={p.id} id={planAnchor(p.id)} className="plan">
        <div className="plan-hd">
          <b>{p.title || changeText(p.change, s.change, kinds)}</b>
          <Tag tone={STATUS_TONE[p.status] ?? ""}>{status}</Tag>
        </div>
        {p.title && <p className="plan-change mono">{changeText(p.change, s.change, kinds)}</p>}
        {p.rationale && <p className="mut2">{p.rationale}</p>}
        {p.reason && <p className="mut2">{phrase(p.reason)}</p>}
        {p.changeGone && <p className="sm warn">{s.changeGone}</p>}
        {p.repositoryChange && <p className="sm warn">{fill(s.repositoryChange, p.repositoryChange)}</p>}
        {waiting && footer}
        {p.evidence?.map((e, i) => (
          <p key={i} className="sm mut2">
            {fill(s.evidence, { statement: e.statement, basis: e.basis })}
          </p>
        ))}
        {p.reasonHidden && <p className="xs mut2"><NeedText need="ai.analyze" text={s.reasonHidden} /></p>}
        {capture && p.status === "proposed" && <CaptureWhat plan={p} />}
        {capture && <CaptureResult plan={p} />}
        {p.status === "proposed" && p.argo && <PlanArgo argo={p.argo} />}
        {p.status === "proposed" && p.hpa && (
          <div className="plan-argo stack crit">
            <p className="xs">{hpaLead(p.hpa, s.hpa)}</p>
          </div>
        )}
        {p.status === "proposed" && p.impact && <PlanImpact impact={p.impact} />}
        {!capture && !manual && !NOT_EXECUTED.has(p.status) && (
          <details className="xs mut2">
            <summary>{fill(s.criteriaTitle, { watch: watchText(p, s) })}</summary>
            <ul>
              {criteriaLines(p, s).map((line, i) => (
                <li key={i}>{line}</li>
              ))}
            </ul>
            {criteriaNotes(p, s).map((note, i) => (
              <p key={i}>{note}</p>
            ))}
          </details>
        )}
        <PlanFacts facts={p.facts} />
        {(() => {
          const unmet = unmetText(planUnmet(p), s);
          return unmet ? <p className="sm warn">{unmet}</p> : null;
        })()}
        {(() => {
          const after = afterRollbackText(p, s);
          return after ? <p className={`sm ${after.tone}`}>{after.text}</p> : null;
        })()}
        <VerifyWhy plan={p} />
        {verificationText(p, s, now) && <p className="sm">{verificationText(p, s, now)}</p>}
        <PreviousUnverified plan={p} now={now} />
        {receiptNotes(p, s).map((note, i) => (
          <p key={i} className={p.needsVerification ? "sm warn" : "xs mut2"}>
            {note}
          </p>
        ))}
        {recoveredAfterTakenText(p, s) && <p className="sm warn">{recoveredAfterTakenText(p, s)}</p>}
        {(() => {
          const note = planNote(p, s, now);
          return note ? <p className="xs mut2">{note}</p> : null;
        })()}
        {(() => {
          const gaps = manual ? "" : planGapsNote(p, s.gaps);
          return gaps ? <p className={p.status === "proposed" ? "xs warn" : "xs mut2"}>{gaps}</p> : null;
        })()}
        {!NOT_EXECUTED.has(p.status) && (
          <ol className="flow4">
            {steps.map((label, i) => (
              <li key={i} className={i < at ? "done" : i === at ? "now" : undefined}>
                {label}
              </li>
            ))}
          </ol>
        )}
        {!waiting && footer}
      </div>
    );
  };

  return (
    <>
      <div className="plans">{plans.map(row)}</div>
      {confirming && (
        <ConfirmModal
          title={s.confirmTitle}
          confirm={s.approve}
          pending={approve.isPending}
          onClose={() => setConfirming(null)}
          onConfirm={() =>
            approve.mutate(confirming.id, {
              onSuccess: () => {
                toast(s.approved);
                setConfirming(null);
              },
              onError: (e) => toast.error(failureText(e, s.errors, s.failed)),
            })
          }
        >
          <p>
            <b>{s.confirmWhat}</b>{t.ui.join.colon}{changeText(confirming.change, s.change, kinds)}
          </p>
          <PreviousUnverified plan={confirming} now={now} />
          {confirming.gaps.length > 0 && <p className="warn">{planGapsNote(confirming, s.gaps)}</p>}
          {confirming.change.kind === "capture_profile" && <CaptureWhat plan={confirming} />}
          {confirming.repositoryChange && <p className="warn">{fill(s.repositoryChange, confirming.repositoryChange)}</p>}
          {confirming.argo && <PlanArgo argo={confirming.argo} />}
          {confirming.impact && <PlanImpact impact={confirming.impact} />}
          {confirming.criteria.length > 0 && <p>{fill(s.confirmWatch, { watch: watchText(confirming, s), criteria: criteriaLines(confirming, s).join(s.criteriaSep) })}</p>}
          {criteriaNotes(confirming, s).map((note, i) => (
            <p key={i} className="mut2">
              {note}
            </p>
          ))}
          <p className="mut2">{confirmRevertText(confirming, s)}</p>
          <p className="mut2">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
    </>
  );
}
