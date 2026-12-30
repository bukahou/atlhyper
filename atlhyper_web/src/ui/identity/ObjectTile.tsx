"use client";

/** 句子前面的图标：说的是哪个服务（或背后的工作负载）认得出时才有；节点、数据库这些没有 */
import { ServiceTile } from "./Tile";
import { useIdentityTitle } from "./ServiceName";
import { useIdentity } from "./useIdentity";

const KINDS = new Set(["service", "deployment", "statefulset", "daemonset"]);

export function ObjectTile({ kind, namespace, name, environment }: { kind?: string; namespace?: string; name?: string; environment?: string }) {
  const of = useIdentity()({ name: name ?? "", namespace, environment });
  const title = useIdentityTitle();
  if (!KINDS.has(kind?.toLowerCase() ?? "") || !of.known) return null;
  return (
    <span className="obj-tile" title={title(of)}>
      <ServiceTile of={of} small />
    </span>
  );
}
