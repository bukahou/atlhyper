"use client";

/**
 * 抓剖析的方案（只读）：会做什么（连哪个 Pod 抓哪种剖析、不改任何东西）与抓到了什么（那一句结论、「看剖析」）。
 * 结论含函数名，后端按 profiles.read 裁剪：锁住时只写要什么权限；过了保留期写已删。
 */
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { Btn } from "@/ui/primitives/basic";
import { useProfileNoteText } from "@/ui/profiles/note-text";
import { NeedText } from "@/ui/states/Locked";

/** 批准前看的那一句：只读，连哪个 Pod（没定时写「一个能抓的 Pod」） */
export function CaptureWhat({ plan }: { plan: ActionPlan }) {
  const { t } = useI18n();
  const c = t.ui.incidents.plans.capture;
  const kind = t.ui.profiles.kindShort[plan.change.profileKind ?? ""] ?? plan.change.profileKind ?? "";
  return <p className="xs mut2">{fill(c.readOnly, { pod: plan.change.pod || c.anyPod, kind })}</p>;
}

/** 抓到了：结论一句 +「看剖析」；锁住、过期各一句 */
export function CaptureResult({ plan }: { plan: ActionPlan }) {
  const { t } = useI18n();
  const c = t.ui.incidents.plans.capture;
  const noteText = useProfileNoteText();
  const r = plan.result;
  if (!r) return null;
  if (r.expired) return <p className="xs mut2">{c.expired}</p>;
  return (
    <div className="row wrap">
      <span className="grow">{r.locked ? <span className="mut2"><NeedText need="profiles.read" text={c.locked} /></span> : r.note ? noteText(r.note) : null}</span>
      {r.service && r.profileId && (
        <Btn small href={paths.serviceProfile(r.namespace, r.service, r.profileId, r.environment)}>
          {c.view}
        </Btn>
      )}
    </div>
  );
}
