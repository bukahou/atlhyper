"use client";

/**
 * 「显示所在节点」：按 K8s 节点归组的服务（后端归好组、排好序）。点一个节点，图上标出它上面的服务；再点一次取消。
 */
import type { ServiceMapView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";

export function MapHosts({ graph, picked, onPick }: { graph: ServiceMapView; picked: string; onPick: (node: string) => void }) {
  const { t } = useI18n();
  const h = t.ui.services.graph.hosts;
  const byId = new Map(graph.nodes.map((n) => [n.id, n]));
  if (graph.hosts.length === 0) return <p className="sm mut2" style={{ padding: "0 16px 14px" }}>{h.none}</p>;
  return (
    <div style={{ padding: "0 16px 14px" }}>
      <div className="mut2 xs">{h.hint}</div>
      {graph.hosts.map((x) => (
        <div key={x.node} className="dep">
          <button type="button" className={`chip mono${picked === x.node ? " on" : ""}`} aria-pressed={picked === x.node} onClick={() => onPick(picked === x.node ? "" : x.node)}>
            {x.node}
          </button>
          <span>
            {x.serviceIds.map((id) => {
              const n = byId.get(id);
              const tone = n?.status.tone === "crit" || n?.status.tone === "warn" ? n.status.tone : "";
              return (
                <Tag key={id} tone={tone}>
                  {n?.identity?.short ?? n?.name ?? id}
                </Tag>
              );
            })}
          </span>
          <em>
            {x.troubled > 0 ? fill(h.troubled, { n: x.troubled }) : ""} <UiLink href={paths.node(x.node)}>{h.open}</UiLink>
          </em>
        </div>
      ))}
    </div>
  );
}
