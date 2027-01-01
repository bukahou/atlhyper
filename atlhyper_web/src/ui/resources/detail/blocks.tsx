"use client";

/**
 * 抽屉里各类共用的块：小标题、键值表、容器卡片、Pod 列表。数据都是后端算好的；这里只做本地化与单位显示。
 */
import type { ReactNode } from "react";
import type { DetailContainer, DetailPod, DetailProbe, DetailRef, DetailResources } from "@/api/resource-detail";
import type { ListCollection } from "@/api/list-collection";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { ago } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Dot, Tag, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";
import { ownerHref } from "../owner-href";
import { Related } from "./Related";

export type DetailTexts = ReturnType<typeof useI18n>["t"]["ui"]["resources"]["detail"];

export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div>
      <h2>{title}</h2>
      {children}
    </div>
  );
}

/** 键值表；值为 null / undefined 的行不显示 */
export function Kv({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="kv">
      {rows
        .filter(([, v]) => v !== null && v !== undefined && v !== "")
        .map(([k, v]) => (
          <div key={k} style={{ display: "contents" }}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
    </dl>
  );
}

export const mono = (v: ReactNode) => <span className="mono">{v}</span>;

const cpuText = (v: number | null, d: DetailTexts) => (v === null ? d.notSet : fill(d.cores, { n: Math.round(v * 100) / 100 }));
const memText = (v: number | null, d: DetailTexts) => (v === null ? d.notSet : formatBytes(v, v >= 1 << 30 ? 1 : 0));

export function resourceRows(req: DetailResources, lim: DetailResources, d: DetailTexts): [string, ReactNode][] {
  return [
    [d.cpu, fill(d.requestLimit, { request: cpuText(req.cpuCores, d), limit: cpuText(lim.cpuCores, d) })],
    [d.memory, fill(d.requestLimit, { request: memText(req.memoryBytes, d), limit: memText(lim.memoryBytes, d) })],
  ];
}

export function probeText(p: DetailProbe | null, d: DetailTexts): ReactNode {
  if (!p) return null;
  return mono(fill(d.probe[p.type] ?? p.type, { path: p.path || "/", port: p.port, command: p.command }));
}

/** 模板里的一个容器：镜像、申请与上限、健康检查、端口；extra 放 Pod 才有的状态 */
export function ContainerCard({ c, tone = "", extra }: { c: DetailContainer; tone?: Tone; extra?: [string, ReactNode][] }) {
  const { t } = useI18n();
  const d = t.ui.resources.detail;
  return (
    <div className="card pad">
      <div className="row">
        <span className="nm">
          <Dot tone={tone} />
          <b>{c.name}</b>
          {c.sidecar && <Tag>{d.sidecar}</Tag>}
        </span>
        <span className="num end mono clip" title={c.image}>{c.image}</span>
      </div>
      <Kv
        rows={[
          ...(extra ?? []),
          ...resourceRows(c.requests, c.limits, d),
          [d.readiness, probeText(c.readiness, d)],
          [d.liveness, probeText(c.liveness, d)],
          [d.ports, c.ports.length > 0 ? mono(c.ports.map((p) => `${p.port} / ${p.protocol}`).join(", ")) : null],
        ]}
      />
    </div>
  );
}

const LEVEL_TONE: Record<string, Tone> = { error: "crit", warning: "warn", success: "ok" };

/** 工作负载下面的 Pod：点了打开那个 Pod 的抽屉；collection 是 Pod 那一节这一轮采没采到 */
export function PodRows({ pods, collection }: { pods: DetailPod[]; collection: ListCollection }) {
  const { t } = useI18n();
  const d = t.ui.resources.detail;
  const reasons = t.ui.infra.node.pods.reasons;
  const now = useNow(60_000);
  return (
    <Related collection={collection} empty={d.noPods} isEmpty={pods.length === 0}>
      <div>
        {pods.map((p) => (
          <UiLink key={p.name} className="inc" href={paths.resources("pod", { namespace: p.namespace, name: p.name })}>
            <Dot tone={LEVEL_TONE[p.statusLevel] ?? ""} />
            <b className="mono">{p.name}</b>
            <span>
              {[p.node, p.statusReason ? (reasons[p.statusReason] ?? p.statusReason) : null, ago(p.createdAt, now, t.ui.time.ago), p.restarts > 0 ? `${d.restarts} ${fill(d.restartsN, { n: p.restarts })}` : d.noRestart]
                .filter(Boolean)
                .join(" · ")}
            </span>
          </UiLink>
        ))}
      </div>
    </Related>
  );
}

/** 「属于 Deployment api」「由 CronJob sync 创建」：点了打开上层对象；没有它的清单（自定义资源等）时只写名字 */
export function OwnerLine({ owner, text }: { owner: DetailRef; text: string }) {
  const { t } = useI18n();
  const kindName = t.ui.resources.kinds[owner.kind] ?? (owner.kind === "node" ? "Node" : owner.kind);
  const href = ownerHref(owner, t.ui.resources.kinds);
  const [before, after] = text.split("{name}");
  return (
    <p className="sm">
      {fill(before, { kind: kindName })}
      {href ? <UiLink className="mono" href={href}>{owner.name}</UiLink> : <b className="mono">{owner.name}</b>}
      {after}
    </p>
  );
}

/** 「谁在用」：点了打开那个对象的抽屉；collection 是这一节这一轮采没采到 */
export function RefRows({ refs, empty, collection }: { refs: DetailRef[]; empty: string; collection: ListCollection }) {
  const { t } = useI18n();
  return (
    <Related collection={collection} empty={empty} isEmpty={refs.length === 0}>
      <div>
        {refs.map((r) => (
          <UiLink key={`${r.kind}/${r.namespace}/${r.name}`} className="inc done" href={paths.resources(r.kind, { namespace: r.namespace, name: r.name })}>
            <Dot tone="" />
            <b className="mono">{r.name}</b>
            <span>{t.ui.resources.kinds[r.kind] ?? r.kind}</span>
          </UiLink>
        ))}
      </div>
    </Related>
  );
}
