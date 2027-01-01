"use client";

/** 框里的一块：图标、短名字、每秒多少请求与 P95、好不好。别的框里的服务用虚线框，写明是哪个应用的 */
import type { ServiceMapNode } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, rpsText } from "@/lib/format/number";
import { OtherTile, ServiceTile } from "@/ui/identity/Tile";
import { Dot } from "@/ui/primitives/basic";
import type { BoxLayout, MapTile } from "@/ui/services/map-layout";
import { mapNodeTone } from "@/ui/services/map-tone";
import { mapNodeName } from "@/ui/services/map-name";

interface MapTileButtonProps {
  tile: MapTile;
  node: ServiceMapNode;
  layout: BoxLayout;
  selected: boolean;
  dim: boolean;
  onSelect: () => void;
}

export function MapTileButton({ tile, node, layout, selected, dim, onSelect }: MapTileButtonProps) {
  const { t } = useI18n();
  const s = t.ui.services;
  const pos = layout.at[tile.key];
  const id = node.identity;
  const tone = mapNodeTone(node);
  const name = id?.short ?? mapNodeName(node, s.graph.randomDb);
  const rps = tile.rps === null ? "" : rpsText(tile.rps, s.units.perSec);
  const facts = tile.guest ? [id?.app, id?.environment] : [rps, node.kind === "service" && node.rps > 0 && !layout.compact ? msText(node.p95Ms, s.units) : ""];
  const sub = facts.filter(Boolean).join(" · ");
  const status = node.status.tone === "ok" ? "" : (s.status[node.status.code] ?? node.status.code);
  return (
    <button
      type="button"
      className={["mtile", tone, selected && "sel", dim && "dim", tile.guest && "guest", layout.compact && "low"].filter(Boolean).join(" ")}
      style={{ left: pos.x, top: pos.y, width: layout.tileWidth, height: layout.tileHeight }}
      title={[node.name, id?.environment, sub, status].filter(Boolean).join("\n")}
      aria-pressed={selected}
      onClick={onSelect}
    >
      {id ? <ServiceTile of={id} /> : <OtherTile mark={node.mark} />}
      <span>
        <b>{name}</b>
        {sub && <small>{sub}</small>}
      </span>
      {node.kind !== "database" && <Dot tone={tone || (node.status.tone === "ok" ? "ok" : "")} />}
    </button>
  );
}
