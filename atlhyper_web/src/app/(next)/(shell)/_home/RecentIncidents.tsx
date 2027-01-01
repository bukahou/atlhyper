"use client";

/** 最近出过的事：每条一句谁坏成什么样，下面写多久好的、为什么；计划内的不列。字与事件页同一份 */
import { subjectRef } from "@/ui/identity/subject-ref";
import { EnvGroupTag } from "@/ui/identity/EnvGroupTag";
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { useQuery } from "@tanstack/react-query";
import type { Incident } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { rowText, whenText } from "@/lib/incident/list-row";
import { recentNote } from "@/lib/incident/recent";
import { incidentPageQuery } from "@/queries/aiops";
import { fill } from "@/lib/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { durationLabel, incidentStateText, isActive, SEVERITY_TONE } from "@/lib/incident/format";
import { useWhatTexts } from "@/ui/incidents/useWhat";
import { paths } from "@/lib/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";

const SHOWN = 3;

/** last7d：最近 7 天几起；不知道的不写。without：上面已经说着的那一起，这里不再列 */
export function RecentIncidents({ clusterId, className, last7d, without = "" }: { clusterId: string; className: string; last7d?: number | null; without?: string }) {
  const { t } = useI18n();
  const h = t.ui.home.recent;
  const query = useQuery(incidentPageQuery(clusterId, SHOWN + (without ? 1 : 0)));
  const rows = (query.data?.incidents ?? []).filter((x) => x.id !== without).slice(0, SHOWN);
  return (
    <Card title={h.title} aside={<UiLink href={paths.incidents()}>{last7d == null ? h.all : fill(h.week, { n: last7d })}</UiLink>} className={`${className} g-list`}>
      <QueryBlock query={query} requireCluster isEmpty={() => rows.length === 0} empty={h.empty}>
        {(d) => rows.map((x) => <Row key={x.id} x={x} hidden={d.causesHidden} />)}
      </QueryBlock>
    </Card>
  );
}

function Row({ x, hidden }: { x: Incident; hidden: boolean }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const texts = useWhatTexts();
  const now = useNow(60_000);
  const live = isActive(x.state);
  const odd = x.closeReason === "stale" || x.closeReason === "new_usual" || x.state === "recovery";
  const ended = x.clearing ? s.stateClearing : x.endUnknown ? s.stateLost : odd ? incidentStateText(x, s, t.ui.incidentPage.newUsual.inList.state) : "";
  const note = recentNote(x, { copy: t.ui.home.recent, list: t.ui.incidentList, lasted: durationLabel(x.activeSeconds, s.duration), ended, hidden });
  return (
    <div className="g-li">
      <Dot tone={live ? (SEVERITY_TONE[x.severity] ?? "") : ""} />
      <div>
        <b className="what-line">
          <ObjectTile {...subjectRef(x)} />
          <UiLink href={paths.incident(x.id)}>{rowText(x, live, texts).title}</UiLink>
          <EnvGroupTag group={x.envGroup} />
        </b>
        <small className="g-clip">{note}</small>
      </div>
      <time>{whenText(x.startedAt, now, t.ui.incidentList)}</time>
    </div>
  );
}
