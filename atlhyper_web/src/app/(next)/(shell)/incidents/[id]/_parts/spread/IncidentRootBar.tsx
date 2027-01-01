"use client";

/**
 * 组员页顶上那一行：「这一起按依赖路径归到 <源头> 下 … · 看源头」，下面一行是依赖路径（经 …）。
 * 说哪一种由后端按两起现在的状态定（rootNote.code），路径取详情的 root（同一份）；没有归到过源头下时不显示。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fillTemplate } from "@/lib/incident/view-format";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/lib/paths";
import { LinkPath } from "./IncidentLinksCard";

export function IncidentRootBar({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const g = t.aiops.grouping;
  const note = detail.rootNote;
  if (!note) return null;
  return (
    <div className="owner-bar c12">
      <Icon name="graph" />
      <span className="grow">
        {fillTemplate(g.rootNote[note.code], { root: note.rootSubjectName || note.rootIncidentId })}
        {detail.root && (
          <small className="mut2" style={{ display: "block" }}>
            <LinkPath link={detail.root} />
          </small>
        )}
      </span>
      <Btn small href={paths.incident(note.rootIncidentId)}>{g.rootNoteView}</Btn>
    </div>
  );
}
