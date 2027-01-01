"use client";

/**
 * 抽屉里网络与存储几类自己的块：Service、Ingress、NetworkPolicy、PV、PVC。
 */
import type { DetailPolicyRule, IngressDetail, K8sServiceDetail, NetworkPolicyDetail, PVCDetail, PVDetail } from "@/api/resource-detail";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Dot, Tag, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";
import { statusTag } from "../lists/status";
import { toneOf } from "../KindTable";
import { Kv, mono, RefRows, Section } from "./blocks";
import { Related } from "./Related";

function useTexts() {
  const { t } = useI18n();
  return { s: t.ui.resources, d: t.ui.resources.detail, j: t.ui.join, now: useNow(60_000) };
}

export function ServiceBody({ x }: { x: K8sServiceDetail }) {
  const { s, d, now, j } = useTexts();
  return (
    <>
      <div className="row wrap">
        <Btn small href={paths.service(x.namespace, x.name)}>{d.viewService}</Btn>
      </div>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.type, d.svcType[x.type] ?? x.type],
            [d.clusterIP, x.clusterIP ? mono(x.clusterIP) : null],
            [d.externalIPs, x.externalIPs.length + x.loadBalancerIngress.length > 0 ? mono([...x.externalIPs, ...x.loadBalancerIngress].join(", ")) : null],
            [d.externalName, x.externalName ? mono(x.externalName) : null],
            [
              d.ports,
              x.ports.length > 0
                ? mono(x.ports.map((p) => fill(d.portMap, { port: p.port, target: p.targetPort || p.port, proto: p.protocol }) + (p.nodePort ? fill(d.nodePort, { n: p.nodePort }) : "")).join(j.clause))
                : null,
            ],
            [d.selector, x.selector ? mono(x.selector) : null],
            [d.affinity, x.sessionAffinity === "ClientIP" ? d.affinityClientIP : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.backends}>
        <Related collection={x.backendsCollection} empty={d.noBackends} isEmpty={x.backends.length === 0}>
          <div>
            {x.backends.map((b) => {
              const body = (
                <>
                  <Dot tone={b.ready ? "ok" : "warn"} />
                  <b className="mono">{b.pod || b.address}</b>
                  <span>{[b.address, b.node, b.ready ? d.backendReady : d.backendNotReady].filter(Boolean).join(" · ")}</span>
                </>
              );
              return b.pod ? (
                <UiLink key={`${b.pod}-${b.address}`} className="inc" href={paths.resources("pod", { namespace: x.namespace, name: b.pod })}>
                  {body}
                </UiLink>
              ) : (
                <div key={b.address} className="inc">
                  {body}
                </div>
              );
            })}
          </div>
        </Related>
      </Section>
    </>
  );
}

export function IngressBody({ x }: { x: IngressDetail }) {
  const { s, d, now, j } = useTexts();
  return (
    <>
      {x.sloHosts.length > 0 && (
        <div className="row wrap">
          {x.sloHosts.map((h) => (
            <Btn key={h} small href={paths.slo(h)}>
              {fill(d.viewSlo, { host: h })}
            </Btn>
          ))}
        </div>
      )}
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.ingressClass, x.ingressClass ? mono(x.ingressClass) : null],
            [d.tls, x.tls.length > 0 ? x.tls.map((t) => fill(d.tlsText, { hosts: t.hosts.join(", ") || "*", secret: t.secret || "—" })).join(j.clause) : d.noTls],
            [d.lb, x.loadBalancer.length > 0 ? mono(x.loadBalancer.join(", ")) : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.rules}>
        <div>
          {x.rules.map((r) => (
            <div key={`${r.host}${r.path}`} className="inc">
              <Dot tone={toneOf(r.status.tone)} />
              <b className="mono">
                {r.host}
                {r.path} → {r.service ? <UiLink href={paths.resources("service", { namespace: x.namespace, name: r.service })}>{r.service}</UiLink> : "—"} : {r.port}
              </b>
              <span>{statusTag("ingress", r.status, s)}</span>
            </div>
          ))}
        </div>
      </Section>
      {x.certs.length > 0 && <IngressCerts certs={x.certs} />}
    </>
  );
}

/** TLS 里每个域名从外面看到的证书：状态由后端判（与探测页同一个判断），这里只选句子 */
function IngressCerts({ certs }: { certs: IngressDetail["certs"] }) {
  const { d, now } = useTexts();
  return (
    <Section title={d.certs}>
      <div>
        {certs.map((c) => (
          <div key={c.host} className="inc">
            <Dot tone={c.state === "expiring" ? "warn" : c.state === "ok" ? "ok" : ""} />
            <b className="mono">{c.host}</b>
            <span>
              {fill(d.cert[c.state] ?? c.state, { date: c.notAfter ? shortDateTime(c.notAfter, now) : "", days: c.daysLeft ?? "" })}
              {c.state === "expiring" && <Tag tone="warn">{d.certExpiringTag}</Tag>}
            </span>
          </div>
        ))}
      </div>
      <p className="xs mut2">{d.certNote}</p>
    </Section>
  );
}

function PolicyRules({ rules, namespace }: { rules: DetailPolicyRule[]; namespace: string }) {
  const { d, j } = useTexts();
  const peerText = (p: DetailPolicyRule["peers"][number]) => {
    if (p.type === "pods") return p.selector ? fill(d.peer.pods, { selector: p.selector }) : d.peer.podsAll;
    if (p.type === "namespaces") return p.selector ? fill(d.peer.namespaces, { selector: p.selector }) : d.peer.namespacesAll;
    if (p.type === "ip_block") return fill(d.peer.ip_block, { cidr: p.cidr }) + (p.except.length > 0 ? fill(d.ipExcept, { except: p.except.join(", ") }) : "");
    return d.peer.all;
  };
  return (
    <div>
      {rules.map((r, i) => (
        <div key={`${namespace}-${i}`} className="inc">
          <Dot tone="ok" />
          <b>{r.peers.length > 0 ? r.peers.map(peerText).join(j.clause) : d.anyPeer}</b>
          <span className="mono">{r.ports.length > 0 ? r.ports.join(", ") : d.anyPort}</span>
        </div>
      ))}
    </div>
  );
}

export function NetworkPolicyBody({ x }: { x: NetworkPolicyDetail }) {
  const { s, d, now } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.podSelector, x.podSelector ? mono(x.podSelector) : d.allPodsInNs],
            [d.direction.ingress, d.directionText[x.ingress] ?? x.ingress],
            [d.direction.egress, d.directionText[x.egress] ?? x.egress],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      {x.ingress === "listed" && (
        <Section title={d.allowIn}>
          <PolicyRules rules={x.ingressRules} namespace={x.namespace} />
        </Section>
      )}
      {x.egress === "listed" && (
        <Section title={d.allowOut}>
          <PolicyRules rules={x.egressRules} namespace={x.namespace} />
        </Section>
      )}
    </>
  );
}

export function PVBody({ x }: { x: PVDetail }) {
  const { s, d, now, j } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.capacity, mono(x.capacity)],
            [d.accessModes, x.accessModes.map((m) => s.accessMode[m] ?? m).join(j.list)],
            [d.reclaim, s.reclaim[x.reclaimPolicy] ?? x.reclaimPolicy],
            [d.storageClass, x.storageClass ? mono(x.storageClass) : null],
            [d.source, x.source ? mono(x.source) : null],
            [d.claim, x.claim ? <UiLink className="mono" href={paths.resources("persistentvolumeclaim", { namespace: x.claim.namespace, name: x.claim.name })}>{`${x.claim.namespace} / ${x.claim.name}`}</UiLink> : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.usedBy}>
        <RefRows refs={x.usedBy} empty={d.nobody} collection={x.usedByCollection} />
      </Section>
    </>
  );
}

export function PVCBody({ x }: { x: PVCDetail }) {
  const { s, d, now, j } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.requested, x.requested ? mono(x.requested) : null],
            [d.actual, x.actual ? mono(x.actual) : null],
            [d.storageClass, x.storageClass ? mono(x.storageClass) : null],
            [d.accessModes, x.accessModes.map((m) => s.accessMode[m] ?? m).join(j.list) || null],
            [d.volume, x.volume ? <UiLink className="mono" href={paths.resources("persistentvolume", { namespace: "", name: x.volume.name })}>{x.volume.name}</UiLink> : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.usedBy}>
        <RefRows refs={x.usedBy} empty={d.nobody} collection={x.usedByCollection} />
      </Section>
    </>
  );
}
