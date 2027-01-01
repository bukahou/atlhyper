"use client";

/**
 * 服务详情「代码来源」：平时收成一行（认没认出、哪个仓库、线上哪一版），点开看线上提交（Pod 版本分布）、靠什么认出来的、缺什么与按标准怎么补；Pod 的应用容器、四条发现路的证据、跑过的版本。
 * 规则都在后端（codelocate）；要 code.read，没有时锁着。
 */
import { useQuery } from "@tanstack/react-query";
import type { ServiceCodeSourceDetail } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { codeSourceQuery } from "@/queries/code";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Btn, Tag } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card, CardBody, Kv } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { Locked } from "@/ui/states/Locked";
import { paths } from "@/lib/paths";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { isNotFound } from "@/lib/view-error";

export function ServiceCodeSource({ namespace, name, env }: { namespace: string; name: string; env?: string }) {
  const { t } = useI18n();
  const c = t.ui.codeSources;
  const can = useCan()("code.read");
  const { clusterId } = useCurrentCluster();
  const q = useQuery(codeSourceQuery(clusterId, namespace, name, env ?? "", can));
  const settings = <Btn small href={paths.codeSettings(undefined, { namespace, name, env: env ?? "" })}>{c.card.toSettings}</Btn>;
  if (!can) return <Card title={c.card.title} className="c12"><Locked need="code.read" /></Card>;
  if (q.isError) return isNotFound(q.error) ? null : <Card title={c.card.title} className="c12" aside={settings}><LoadFailed query={q} /></Card>;
  const s = q.data?.source;
  return (
    <FoldCard
      title={c.card.title}
      summary={!s ? <span>{c.card.loading}</span> : (
        <>
          <Tag tone={TONES[s.state]}>{c.state[s.state]}</Tag>
          <span className="mono">{[s.repo || s.repoUrl, ...s.live.revisions.map((v) => v.short)].filter(Boolean).join(" · ")}</span>
        </>
      )}
    >
      {q.data && <SourceBody d={q.data} />}
      <CardBody>{settings}</CardBody>
    </FoldCard>
  );
}

const TONES: Record<ServiceCodeSourceDetail["source"]["state"], Tone> = { found: "ok", partial: "warn", none: "crit" };

function SourceBody({ d }: { d: ServiceCodeSourceDetail }) {
  const { t } = useI18n();
  const c = t.ui.codeSources;
  const now = useNow(60_000);
  const s = d.source;
  return (
    <CardBody>
      <Kv
        rows={[
          [c.colState, <span className="row wrap" key="s"><Tag tone={TONES[s.state]}>{c.state[s.state]}</Tag>{s.missing.map((m) => <Tag line key={m}>{c.missing[m]}</Tag>)}</span>],
          [c.colRepo, <span key="r">{s.repoUrl ? <a className="mono" href={s.repoUrl} target="_blank" rel="noreferrer">{s.repo || s.repoUrl}</a> : "—"}
            {s.repoBasis && <span className="xs mut2"> · {fill(c.basisLine, { basis: c.basis[s.repoBasis] })}</span>}
            {s.subdir && <span className="xs mut2"> · {fill(c.subdirLine, { subdir: s.subdir })}</span>}</span>],
          [c.colLive, <span key="l" className="stack">{s.live.rolling && <Tag line>{c.rolling}</Tag>}
            {s.live.revisions.length === 0 ? c.noRevision : s.live.revisions.map((v) => (
              <span key={v.revision} className="mono">{fill(c.revisionPods, { rev: v.short, pods: v.pods })}{v.basis && <span className="xs mut2"> · {c.basis[v.basis]}</span>}</span>
            ))}</span>],
        ]}
      />
      {s.readable !== "ok" && c.readable[s.readable] && <p className="xs mut2">{c.readable[s.readable]}</p>}
      {s.conflict && (
        <p className="xs t-warn">{fill(c.conflict, { registered: s.conflict.registered.repo, discovered: s.conflict.discovered.repo || s.conflict.discovered.repoUrl,
          basis: s.conflict.discovered.basis ? c.basis[s.conflict.discovered.basis] : "" })}</p>
      )}
      {s.hints.map((h) => <p key={h} className="xs mut2">{c.hints[h]}</p>)}
      {d.pods.length > 0 && (
        <Table
          label={c.card.pods}
          columns={[
            { key: "pod", header: c.card.colPod, width: "minmax(180px,1.4fr)" },
            { key: "container", header: c.card.colContainer, width: "minmax(120px,1fr)", wrap: true },
            { key: "revision", header: c.card.colRevision, width: "minmax(120px,1fr)" },
            { key: "meta", header: c.card.colImage, width: "minmax(120px,1fr)" },
          ]}
          rows={d.pods.map((p) => ({
            key: `${p.k8sNamespace}/${p.pod}`,
            cells: {
              pod: <span className="mono">{p.k8sNamespace}/{p.pod}</span>,
              container: <span title={c.containerBasis[p.containerBasis]}>{p.container || p.containers.join(t.ui.join.list)}<span className="xs mut2"> · {c.containerBasis[p.containerBasis]}</span></span>,
              revision: <span className="mono">{p.revision ? p.revision.slice(0, 7) : "—"}{p.revisionBasis && <span className="xs mut2"> · {c.basis[p.revisionBasis]}</span>}</span>,
              meta: <span className="xs">{c.imageMeta[p.imageMeta]}</span>,
            },
          }))}
        />
      )}
      <p className="xs mut2">{c.card.evidence}</p>
      <Kv rows={d.evidence.map((e) => [c.evidenceKind[e.kind], <span key={e.kind}>{c.evidenceStatus[e.status]}{[...e.repos, ...e.revisions].length > 0 && <span className="mono xs"> · {[...e.repos, ...e.revisions].join(t.ui.join.list)}</span>}</span>])} />
      {d.history.length > 0 && (
        <>
          <p className="xs mut2">{c.card.history}</p>
          <ul className="stack">
            {d.history.map((h) => (
              <li key={`${h.container}-${h.digest}`} className="xs">
                <span className="mono">{fill(c.card.historyLine, { revision: h.revision ? h.revision.slice(0, 7) : h.image, first: shortDateTime(h.firstSeen, now), last: shortDateTime(h.lastSeen, now) })}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </CardBody>
  );
}
