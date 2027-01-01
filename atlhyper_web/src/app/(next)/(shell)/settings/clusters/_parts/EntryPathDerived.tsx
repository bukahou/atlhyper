"use client";

/** 入口路径上半：从路由与网关对象推出来的网关与原生 Ingress（只读；推不出的原因由后端给代码） */
import type { EntryPathView } from "@/api/entry-path";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";

export function EntryPathDerived({ derived }: { derived: EntryPathView["derived"] }) {
  const { t } = useI18n();
  const e = t.ui.clusters.entryPath;
  return (
    <div className="entry-part">
      <p className="sm">
        <b>{e.derivedTitle}</b>
      </p>
      <p className="xs mut2">{e.derivedHint}</p>
      {!derived.hasSnapshot && <p className="sm mut">{e.noSnapshot}</p>}
      {derived.gatewaysNotCollected && <p className="sm t-warn">{e.gatewaysNotCollected}</p>}
      {derived.hasSnapshot && derived.gateways.length === 0 && <p className="sm mut">{e.noGateways}</p>}
      {derived.gateways.map((g) => (
        <div key={`${g.namespace}/${g.name}`}>
          <p className="sm">
            <b className="mono">{fill(e.gateway, { namespace: g.namespace, name: g.name })}</b>
            {g.className && <span className="mut2"> · {fill(e.gatewayClass, { name: g.className })}</span>}
          </p>
          <p className="xs mut">{fill(e.gatewayRoutes, { n: g.routes.length, hosts: g.hosts.length })}</p>
          <HostList hosts={g.hosts} />
          <p className={g.workload ? "xs" : "xs mut2"}>
            {g.workload ? fill(e.gatewayWorkload, { kind: g.workload.kind, namespace: g.workload.namespace, name: g.workload.name }) : (e.workloadUnknown[g.workloadUnknown] ?? g.workloadUnknown)}
          </p>
        </div>
      ))}
      {derived.ingresses.length > 0 && <p className="xs mut2">{e.ingressHint}</p>}
      {derived.ingresses.map((ing) => (
        <div key={`${ing.namespace}/${ing.name}`}>
          <p className="sm">
            <span className="mono">{fill(e.ingress, { namespace: ing.namespace, name: ing.name })}</span>
            {ing.className && <span className="mut2"> · {fill(e.ingressClass, { name: ing.className })}</span>}
          </p>
          <HostList hosts={ing.hosts} />
        </div>
      ))}
    </div>
  );
}

/** 域名一个一格，按宽度排成几列 */
function HostList({ hosts }: { hosts: string[] }) {
  if (hosts.length === 0) return null;
  return (
    <ul className="hosts">
      {hosts.map((h) => (
        <li key={h}>{h}</li>
      ))}
    </ul>
  );
}
