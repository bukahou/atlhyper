"use client";

/**
 * 「主要是谁」：节点或外面的机器上 CPU、内存、磁盘出事时，一句话写开始那会儿哪几个程序用得最多，点过去看那台机器的那一段。
 * 说不出时写为什么。与用量无关的事件、没有权限的（程序名要 programs.read）不占地方，也不发请求
 */
import { useQuery } from "@tanstack/react-query";
import type { IncidentPrograms } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { incidentProgramsQuery } from "@/queries/aiops";
import { usageLine } from "@/ui/infra/usage/incident-usage";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { fill } from "@/lib/format/template";
import { LoadFailed } from "@/ui/states/LoadFailed";

type Usage = IncidentPrograms["items"][number];

export function WhoUsed({ incidentId }: { incidentId: string }) {
  const { t } = useI18n();
  const can = useCan()("programs.read");
  const query = useQuery(incidentProgramsQuery(incidentId, can));
  const { data } = query;
  if (can && !data && query.isError) return <ul className="g-using"><li><LoadFailed line query={query} what={t.ui.whoUses.incident.notLoaded} /></li></ul>;
  if (!can || !data?.items.length) return null;
  const go = (u: Usage) => (u.outside ? paths.machine : paths.node)(u.host, { from: u.from, to: u.to });
  return (
    <ul className="g-using">
      {data.items.map((u) => (
        <li key={`${u.outside}-${u.host}-${u.resource}`}>
          <span>{usageLine(u, t.ui.whoUses, t.ui.what.listSep)}</span>
          {u.state === "ok" && <UiLink className="ed-link" href={go(u)}>{fill(t.ui.whoUses.incident.see, { host: u.host })} →</UiLink>}
        </li>
      ))}
    </ul>
  );
}
