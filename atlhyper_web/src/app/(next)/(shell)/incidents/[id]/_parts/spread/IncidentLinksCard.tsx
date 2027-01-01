"use client";

/**
 * 归并关系：这起事件归到了哪个源头（带依赖路径），或者它是源头时，受它影响、归到它下面的事件；
 * 另有被它连带、自己没开事件的对象时（或没取到调用数据时）跟着一张「被连带」。都没有时不显示这一块。
 */
import { subjectRef } from "@/ui/identity/subject-ref";
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { objectName, subjectNameOf } from "@/lib/incident/object-name";
import type { IncidentDetail } from "@/api/aiops";
import type { IncidentLinkDetail } from "@/types/incident-grouping";
import { useI18n } from "@/i18n/context";
import { fillTemplate } from "@/lib/incident/view-format";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { SEVERITY_TONE } from "@/lib/incident/format";
import { paths } from "@/lib/paths";
import { labelText, showAffected } from "@/lib/incident/affected";
import { Fold } from "../Fold";
import { IncidentAffectedList } from "./IncidentAffected";

export const IMPACTED_ANCHOR = "incident-impacted";
export const AFFECTED_ANCHOR = "incident-affected";

/** 依赖路径「经 A → 调用 → B」（事件页顶上那一行也用） */
export function LinkPath({ link }: { link: IncidentLinkDetail }) {
  const { t } = useI18n();
  const g = t.aiops.grouping;
  return (
    <span>
      {g.via}{" "}
      {(link.path ?? []).map((step, i) => (
        <span key={`${step.entityKey}-${i}`} className="mono">
          {step.edge && ` → ${g.edge[step.edge as keyof typeof g.edge] ?? step.edge} → `}
          {labelText(objectName(step.type, step.name, t.ui.what), step.environment, g)}
        </span>
      ))}
    </span>
  );
}

export function IncidentLinksCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const g = t.aiops.grouping;
  const affected = showAffected(detail) && (
    <Fold id={AFFECTED_ANCHOR} title={fillTemplate(g.affectedTitle, { count: detail.impacts.length })} aside={<span>{g.affectedHint}</span>}>
      <IncidentAffectedList detail={detail} />
    </Fold>
  );
  if (!detail.root && detail.impacted.length === 0) return affected || null;
  const row = (l: IncidentLinkDetail) => (
    <UiLink key={l.incidentId} href={paths.incident(l.incidentId)} className="inc">
      <Dot tone={SEVERITY_TONE[l.severity] ?? ""} />
      <b><ObjectTile {...subjectRef(l)} />{subjectNameOf(l, t.ui.what)}</b>
      <LinkPath link={l} />
    </UiLink>
  );
  return (
    <>
      {detail.root ? (
        <Fold title={g.rootLabel} aside={<span>{g.rootLinkHint}</span>}>
          {row(detail.root)}
        </Fold>
      ) : (
        <Fold id={IMPACTED_ANCHOR} title={fillTemplate(g.impactTitle, { count: detail.impacted.length })} aside={<span>{g.impactHint}</span>}>
          {detail.impacted.map(row)}
        </Fold>
      )}
      {affected}
    </>
  );
}
