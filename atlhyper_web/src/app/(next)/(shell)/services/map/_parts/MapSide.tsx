"use client";

/**
 * 依赖图右边：选中的那一块是谁、现在怎么样、去它的链路 / 日志 / 详情、谁在调它、它在调谁（时间花在哪）。
 * 调用关系是从已经取到的这张图里挑出来的；点里面的一个就换成看它。入口没有链路的数，写明它的状态按什么判。
 */
import type { ServiceMapNode, ServiceMapView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, percentText, rpsText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";
import { EnvTag } from "@/ui/identity/ServiceName";
import { OtherTile, ServiceTile } from "@/ui/identity/Tile";
import type { Tone } from "@/types/tone";
import { Btn, Dot } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { MiddlewareLinks } from "@/ui/middleware/MiddlewareLinks";
import { paths } from "@/lib/paths";
import { mapNodeName } from "@/ui/services/map-name";
import { mapNodeTone } from "@/ui/services/map-tone";
import type { MapBox } from "@/ui/services/map-layout";
import { OutsideTag } from "@/ui/services/OutsideTag";
import type { MapSelection } from "./MapBoxCard";

const toneOf = (n: ServiceMapNode): Tone => mapNodeTone(n) || (n.status.tone === "ok" ? "ok" : "");

export function MapSide({ graph, box, selection, onSelect, onClose }: { graph: ServiceMapView; box: MapBox; selection: MapSelection; onSelect: (key: string) => void; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const g = s.graph;
  const nodes = new Map(graph.nodes.map((n) => [n.id, n]));
  const tile = box.tiles.find((x) => x.key === selection.key);
  const n = tile && nodes.get(tile.nodeId);
  if (!tile || !n) return null;
  const nodeOf = (key: string) => nodes.get(box.tiles.find((x) => x.key === key)?.nodeId ?? "");
  const nameOf = (x: ServiceMapNode) => x.identity?.short ?? mapNodeName(x, g.randomDb);
  const service = { name: n.name, namespace: n.namespace, env: n.environment };
  const facts = [
    tile.rps !== null && rpsText(tile.rps, s.units.perSec),
    n.kind === "service" && n.rps > 0 && `P95 ${msText(n.p95Ms, s.units)}`,
    n.kind !== "entry" && n.errorPct > 0 && fill(g.side.failed, { pct: percentText(n.errorPct) }),
  ].filter(Boolean);
  const row = (key: string, value: string) => {
    const x = nodeOf(key);
    if (!x) return null;
    return (
      <button key={key} type="button" className="mside-row" onClick={() => onSelect(key)}>
        {x.identity ? <ServiceTile of={x.identity} small /> : <OtherTile mark={x.mark} small />}
        <b>{nameOf(x)}</b>
        {(x.status.tone === "warn" || x.status.tone === "crit") && <Dot tone={toneOf(x)} />}
        <em>{value}</em>
      </button>
    );
  };
  const callers = box.links.filter((l) => l.target === tile.key);
  const callees = box.links.filter((l) => l.source === tile.key);
  return (
    <aside className={`card mside${selection.picked ? " picked" : ""}`} aria-label={nameOf(n)}>
      <header>
        {n.identity ? <ServiceTile of={n.identity} /> : <OtherTile mark={n.mark} />}
        <h2>{nameOf(n)}</h2>
        {n.identity && <EnvTag of={n.identity} />}
        <button type="button" className="icbtn mside-x" aria-label={t.ui.common.close} title={t.ui.common.close} onClick={onClose}>
          <Icon name="x" />
        </button>
      </header>
      {n.identity && n.identity.short !== n.name && <p className="mut2 sm">{fill(g.side.fullName, { name: n.name })}</p>}
      <p className="mside-state">
        <Dot tone={toneOf(n)} />
        <b>{s.status[n.status.code] ?? n.status.code}</b>
        <span className="mut">{facts.join(" · ")}</span>
      </p>
      {n.kind === "entry" && <p className="sm mut2">{fill(g.side.entryNote, { span: spanText(graph.entryWindowSeconds, t.ui.time.span) })}</p>}
      <OutsideTag outside={n.outside} />
      {n.middleware && n.middleware.length > 0 && <p className="sm"><MiddlewareLinks refs={n.middleware} /></p>}
      {(n.kind === "service" || n.kind === "entry") && (
        <div className="row wrap">
          {n.incidentId && <Btn small variant="danger" href={paths.incident(n.incidentId)}>{g.side.incident}</Btn>}
          {n.kind === "service" && (
            <>
              <Btn small href={paths.traces(service)}>{s.detail.traces}</Btn>
              <Btn small href={paths.logs(service)}>{s.detail.logs}</Btn>
              {n.namespace && <Btn small href={paths.service(n.namespace, n.name, undefined, n.environment || undefined)}>{g.side.open}</Btn>}
            </>
          )}
          {n.kind === "entry" && <Btn small href={paths.slo(n.name)}>{g.side.slo}</Btn>}
        </div>
      )}
      {n.kind !== "entry" && (
        <div>
          <h3>{g.side.callers}</h3>
          {callers.length === 0 && <p className="sm mut2">{g.side.none}</p>}
          {callers.map((l) => row(l.source, l.rps === null ? "" : rpsText(l.rps, s.units.perSec)))}
        </div>
      )}
      {n.kind !== "database" && (
        <div>
          <h3>{n.kind === "entry" ? g.side.goesTo : g.side.callees}</h3>
          {callees.length === 0 && <p className="sm mut2">{g.side.none}</p>}
          {callees.map((l) => row(l.target, n.kind === "entry" ? "" : fill(g.side.timeShare, { pct: Math.round(graph.edges[l.edge]?.timeSharePct ?? 0) })))}
        </div>
      )}
    </aside>
  );
}
