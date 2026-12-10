"use client";

/**
 * 同一时刻一起出问题的一组：这一起属于哪一组、组里有哪些（可点）；代表上写「这一组的调查在这里」，组员上写调查见代表。
 * 组、代表、几起都是后端给的。不在组里时不显示这一块。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { coGroupLines, coGroupTitle } from "@/lib/incident/cogroup";
import { Dot, Tag, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { SEVERITY_TONE } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";

export function IncidentCoGroupCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const c = t.ui.incidents.coGroup;
  const g = detail.coGroup;
  if (!g) return null;
  const lines = coGroupLines(g, c, t.ui.insight.span);
  return (
    <Card title={coGroupTitle(g, c)} aside={<span>{lines.aside}</span>} className="c12">
      <div className="card-bd">
        <p className="sm">
          {lines.head}
          {lines.representative && (
            <>
              {" "}
              <UiLink href={paths.incident(lines.representative.id)}>{lines.representative.name}</UiLink>
            </>
          )}
        </p>
        {g.members.map((m) => (
          <UiLink key={m.incidentId} href={paths.incident(m.incidentId)} className="inc">
            <Dot tone={SEVERITY_TONE[m.severity] ?? ""} />
            <b>{m.subjectName || m.subject}</b>
            <span className="mut2">{t.ui.incidents.state[m.state] ?? m.state}</span>
            {m.incidentId === g.id && <Tag>{c.repTag}</Tag>}
          </UiLink>
        ))}
      </div>
    </Card>
  );
}
