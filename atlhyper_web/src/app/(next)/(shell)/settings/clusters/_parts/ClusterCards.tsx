"use client";

import type { ClusterRegistryItem } from "@/api/cluster-registry";
import type { EnvironmentCluster } from "@/types/environment";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { ago, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Dot, Tag } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { LockedAction } from "@/ui/states/Locked";
import { EnvironmentLine } from "./EnvironmentLine";

export interface ClusterHandlers {
  onRegister: (c: ClusterRegistryItem) => void;
  onToken: (c: ClusterRegistryItem) => void;
  onEdit: (c: ClusterRegistryItem) => void;
  onRemove: (c: ClusterRegistryItem) => void;
}

type Rejection = NonNullable<ClusterRegistryItem["agentProtocolRejection"]>;

// 主控因协议版本拒收了这个集群的 Agent：按码取说法，版本与时刻由后端给
function ProtocolRejected({ rejection: r, since }: { rejection: Rejection; since: (iso: string) => string }) {
  const { t } = useI18n();
  const text = fill(t.ui.clusters.protocolRejected[r.code], { time: since(r.at), agent: r.agentVersion, min: r.minVersion, master: r.masterVersion });
  return <p className="sm t-warn">{text}</p>;
}

export function ClusterCards({ clusters, real, checks, ...h }: { clusters: ClusterRegistryItem[]; real: boolean; checks: EnvironmentCluster[] } & ClusterHandlers) {
  const { t } = useI18n();
  const c = t.ui.clusters;
  const now = useNow(30_000);
  const since = (iso: string) => ago(iso, now, t.ui.time.ago);
  return (
    <div className="prov">
      {clusters.map((cl) => {
        const state = cl.registered ? cl.status : "unregistered";
        const tone = state === "online" ? "ok" : state === "offline" ? "warn" : "";
        const tagText = state === "offline" && cl.lastSeen ? fill(c.offlineFor, { time: since(cl.lastSeen) }) : c.status[state];
        return (
          <section className="card pad" key={cl.clusterId}>
            <div className="row">
              <span className="nm">
                <Dot tone={tone} />
                <b>{cl.name || cl.clusterId}</b>
              </span>
              <span className="end">
                <Tag tone={tone}>{tagText}</Tag>
              </span>
            </div>
            {cl.name && cl.name !== cl.clusterId && <p className="sm mono mut2">{cl.clusterId}</p>}
            {cl.description && <p className="sm mut">{cl.description}</p>}
            {cl.nodeCount !== null && cl.podCount !== null && <p className="sm num">{fill(t.ui.shell.clusterCounts, { nodes: cl.nodeCount, pods: cl.podCount })}</p>}
            <EnvironmentLine check={checks.find((x) => x.clusterId === cl.clusterId)} />
            <p className="sm mut2">
              {!cl.lastSeen ? c.agentNever : fill(cl.agentVersion ? c.agentReport : c.agentNoVersion, { version: cl.agentVersion, time: since(cl.lastSeen) })}
              {cl.agentProtocolVersion !== null && ` · ${fill(c.agentProtocol, { version: cl.agentProtocolVersion })}`}
            </p>
            {cl.agentProtocolRejection && <ProtocolRejected rejection={cl.agentProtocolRejection} since={since} />}
            {cl.registered ? (
              <p className="sm mut2">
                <Icon name="key" /> {cl.tokenIssued ? fill(c.tokenLine, { prefix: cl.tokenPrefix, date: shortDateTime(cl.tokenIssuedAt, now) }) : c.tokenNone}
              </p>
            ) : (
              <p className="sm mut">{c.unregisteredHint}</p>
            )}
            {cl.registered && cl.tokenIssued && cl.status === "online" && !cl.authenticated && <p className="sm t-warn">{c.agentNoToken}</p>}
            <div className="row wrap">
              {!real ? (
                <LockedAction need="clusters.manage">{cl.registered ? c.rotate : c.registerHere}</LockedAction>
              ) : !cl.registered ? (
                <Btn small variant="primary" onClick={() => h.onRegister(cl)}>{c.registerHere}</Btn>
              ) : (
                <>
                  {!cl.tokenIssued && <Btn small onClick={() => h.onToken(cl)}>{c.issue}</Btn>}
                  <Btn small onClick={() => h.onEdit(cl)}>{c.editProfile}</Btn>
                  {cl.tokenIssued && <Btn small onClick={() => h.onToken(cl)}>{c.rotate}</Btn>}
                  <span className="end"><Btn small variant="ghost" onClick={() => h.onRemove(cl)}>{c.remove}</Btn></span>
                </>
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}
