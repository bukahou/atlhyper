"use client";

/**
 * 详情里「网卡」那一行：每块物理网卡一行，最近断过几次、最近一次什么时候；没断过、没有数据各有说法。
 */
import { useI18n } from "@/i18n/context";
import { Dot } from "@/ui/primitives/basic";
import { nicLine, nicTag, type NodeNic } from "./nic-text";

export function NodeNics({ nic }: { nic: NodeNic }) {
  const { t } = useI18n();
  const s = t.ui.infra.nic;
  const now = new Date();
  if (nic.nics.length === 0) return <div className="nics">{s.lines.unknown}</div>;
  return (
    <div className="nics">
      {nic.nics.map((n) => {
        const { warn } = nicTag(n, s);
        const text = nicLine(n, nic.windowHours, s, now);
        return (
          <div key={n.name}>
            <Dot tone={warn ? "warn" : n.state === "steady" ? "ok" : ""} />
            <span className="mono">{n.name}</span>
            {warn ? <b>{text}</b> : <span>{text}</span>}
          </div>
        );
      })}
    </div>
  );
}
