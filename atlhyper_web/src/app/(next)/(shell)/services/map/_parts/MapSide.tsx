"use client";

/**
 * 依赖图下面：选中的方块的数、谁调用它、它调用谁 · 时间花在哪，三栏并排（名字写得全）；服务可以打开详情。入口没有链路的数，写明它的状态按什么判（后端给）。
 * 调用关系是从已加载的这张图里挑出跟它相连的线（不另取数）。
 */
import type { ServiceMapView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { spanText } from "@/ui/format/time";
import { Btn, Dot, Meter, Tag, type Tone } from "@/ui/primitives/basic";
import { Kv } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";
import { distinguishText, mapNodeName } from "@/ui/services/distinguish";
import { OutsideTag } from "@/ui/services/OutsideTag";

const toneOf = (t: string): Tone => (t === "warn" || t === "crit" || t === "ok" ? t : "");

export function MapSide({ graph, selected }: { graph: ServiceMapView; selected: string }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const k = s.detail.calls;
  const n = graph.nodes.find((x) => x.id === selected);
  if (!n) return <section className="card c12 pad"><p className="sm mut2">{s.graph.legend.hint}</p></section>;
  const byId = new Map(graph.nodes.map((x) => [x.id, x]));
  const callers = graph.edges.filter((e) => e.target === n.id);
  const callees = graph.edges.filter((e) => e.source === n.id);
  const tone = toneOf(n.status.tone);
  // 同名的方块按后端给的码加上环境 / 命名空间
  const name = (id: string) => {
    const x = byId.get(id);
    if (!x) return id;
    const tag = distinguishText(x, s);
    const shown = mapNodeName(x, s.graph.randomDb);
    return tag ? `${shown} · ${tag}` : shown;
  };
  return (
    <section className="card c12 mapside">
      <div>
        <div className="row">
          <span className="nm">
            <Dot tone={tone} />
            <b>{mapNodeName(n, s.graph.randomDb)}</b>
            {/* 同一个命名空间与服务名的几个环境是几个节点：标出这个节点的环境（取值原样，后端给） */}
            {n.kind === "service" && n.environment && <Tag line>{n.environment}</Tag>}
          </span>
          <span className="end">
            <Tag tone={n.status.code === "ok" ? "" : tone}>{s.status[n.status.code] ?? n.status.code}</Tag>
          </span>
        </div>
        {n.kind === "entry" && <p className="sm mut2">{fill(s.graph.side.entryNote, { span: spanText(graph.entryWindowSeconds, t.ui.time.span) })}</p>}
        {n.kind !== "entry" && (
          <Kv
            rows={[
              [s.cols.rps, <span key="r" className="mono">{rpsText(n.rps, s.units.perSec)}</span>],
              [s.cols.error, <span key="e" className="mono">{n.errorPct}%</span>],
              ...(n.kind === "service" ? ([[s.cols.p95, <span key="p" className="mono">{msText(n.p95Ms, s.units)}</span>]] as [string, React.ReactNode][]) : []),
            ]}
          />
        )}
        <OutsideTag outside={n.outside} />
        {n.kind === "service" && n.namespace && (
          <Btn small icon="right" href={paths.service(n.namespace, n.name, undefined, n.environment || undefined)}>
            {s.graph.side.open}
          </Btn>
        )}
      </div>
      <div>
        <h3>{k.callers}</h3>
        {callers.length === 0 && <p className="sm mut2">{s.graph.side.none}</p>}
        {callers.map((e) => (
          <div key={e.source} className="dep">
            <span className="nm"><Dot tone="" /><b>{name(e.source)}</b></span>
            <span />
            <em>{e.rps > 0 ? rpsText(e.rps, s.units.perSec) : ""}</em>
          </div>
        ))}
      </div>
      <div>
        <h3>{k.callees}</h3>
        {callees.length === 0 && <p className="sm mut2">{s.graph.side.none}</p>}
        {callees.map((e) => (
          <div key={e.target} className="dep">
            <span className="nm"><Dot tone={toneOf(e.tone === "ok" ? "" : e.tone)} /><b>{name(e.target)}</b></span>
            <Meter value={e.timeSharePct} tone={toneOf(e.tone === "ok" ? "" : e.tone)} />
            <em>{Math.round(e.timeSharePct)}%</em>
          </div>
        ))}
      </div>
    </section>
  );
}
