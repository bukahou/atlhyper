"use client";

/**
 * 抽屉里配置、策略与命名空间几类自己的块：ConfigMap、Secret、ServiceAccount、ResourceQuota、LimitRange、Namespace。
 * ConfigMap / Secret 的内容不在这里（2 级、点「显示」才取，见 ConfigContent）。
 */
import type { ReactNode } from "react";
import type { ConfigMapDetail, LimitRangeDetail, NamespaceDetail, ResourceQuotaDetail, SecretDetail, ServiceAccountDetail } from "@/api/resource-detail";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Dot, MeterValue, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";
import { toneOf } from "../KindTable";
import { statusTag } from "../lists/status";
import { CollectedCount } from "@/ui/states/Collection";
import { Kv, mono, RefRows, Section } from "./blocks";

function useTexts() {
  const { t } = useI18n();
  return { s: t.ui.resources, d: t.ui.resources.detail, now: useNow(60_000) };
}

function KeyList({ keys, empty }: { keys: string[]; empty: string }) {
  if (keys.length === 0) return <p className="sm mut2">{empty}</p>;
  return (
    <div className="chips">
      {keys.map((k) => (
        <span key={k} className="chip mono">
          {k}
        </span>
      ))}
    </div>
  );
}

/** ConfigMap 的键与每个键的大小（后端给字节数，不给内容）；旧版 Agent 没报大小时只列键 */
function KeySizeList({ x, d }: { x: ConfigMapDetail; d: ReturnType<typeof useTexts>["d"] }) {
  if (x.keySizes.length === 0) return <KeyList keys={x.keys} empty={d.noKeys} />;
  return (
    <>
      <Kv rows={x.keySizes.map((k): [string, string] => [k.key, fill(k.binary ? d.keyBinary : d.keySize, { size: formatBytes(k.bytes, 1) })])} />
      <p className="xs mut2">{d.keySizesNote}</p>
    </>
  );
}

export function ConfigMapBody({ x }: { x: ConfigMapDetail }) {
  const { s, d, now } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.keys, fill(d.keysN, { n: x.keys.length })],
            [d.lastChange, x.lastChange ? shortDateTime(x.lastChange, now) : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.keys}>
        <KeySizeList x={x} d={d} />
      </Section>
      <Section title={d.usedBy}>
        <RefRows refs={x.usedBy} empty={d.nobody} collection={x.usedByCollection} />
      </Section>
    </>
  );
}

export function SecretBody({ x }: { x: SecretDetail }) {
  const { s, d, now } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.type, s.secretType[x.type] ?? x.type],
            [d.keys, fill(d.keysN, { n: x.keys.length })],
            [d.lastChange, x.lastChange ? shortDateTime(x.lastChange, now) : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.keys}>
        <KeyList keys={x.keys} empty={d.noKeys} />
      </Section>
      <Section title={d.usedBy}>
        <RefRows refs={x.usedBy} empty={d.nobody} collection={x.usedByCollection} />
      </Section>
    </>
  );
}

export function ServiceAccountBody({ x }: { x: ServiceAccountDetail }) {
  const { s, d, now } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.automount, x.automount === null ? d.automountDefault : x.automount ? s.yes : s.no],
            [d.pullSecrets, x.imagePullSecrets.length > 0 ? mono(x.imagePullSecrets.join(", ")) : d.noneText],
            [d.tokenSecrets, x.secrets.length > 0 ? mono(x.secrets.join(", ")) : null],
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

const ratioTone = (r: number | null): Tone => (r === null ? "" : r >= 1 ? "crit" : r >= 0.9 ? "warn" : "");

export function ResourceQuotaBody({ x }: { x: ResourceQuotaDetail }) {
  const { s, d } = useTexts();
  return (
    <>
      <Section title={d.usage}>
        <Kv
          rows={[
            ...x.usage.map((u): [string, ReactNode] => [
              u.resource,
              u.ratio === null ? (
                mono(`${u.used} / ${u.hard}`)
              ) : (
                <MeterValue key={u.resource} value={Math.min(100, u.ratio * 100)} tone={ratioTone(u.ratio)}>
                  {`${u.used} / ${u.hard}`}
                </MeterValue>
              ),
            ]),
            [d.scopes, x.scopes.length > 0 ? mono(x.scopes.join(", ")) : null],
          ]}
        />
      </Section>
      <div>{statusTag("resourcequota", x.status, s)}</div>
    </>
  );
}

export function LimitRangeBody({ x }: { x: LimitRangeDetail }) {
  const { d } = useTexts();
  const c = d.limitCols;
  return (
    <>
      {x.groups.map((g) => (
        <Section key={g.type} title={d.limitTypes[g.type] ?? g.type}>
          {g.limits.map((l) => (
            <Kv
              key={l.resource}
              rows={[
                [c.resource, mono(l.resource)],
                [c.defaultRequest, l.defaultRequest ? mono(l.defaultRequest) : null],
                [c.default, l.default ? mono(l.default) : null],
                [c.min, l.min ? mono(l.min) : null],
                [c.max, l.max ? mono(l.max) : null],
              ]}
            />
          ))}
        </Section>
      ))}
    </>
  );
}

export function NamespaceBody({ x }: { x: NamespaceDetail }) {
  const { s, d, now } = useTexts();
  const labels = Object.entries(x.labels);
  return (
    <>
      <Section title={d.contents}>
        <Kv
          rows={x.counts.map((c) => [
            s.kinds[c.kind] ?? c.kind,
            <CollectedCount key={c.kind} collection={c.collection}>
              <span>
                {fill(d.countN, { n: c.count })}
                {c.abnormal ? <span className="hot">{fill(d.abnormalN, { n: c.abnormal })}</span> : null}
              </span>
            </CollectedCount>,
          ])}
        />
      </Section>
      {x.quotas.length > 0 && (
        <Section title={d.quotas}>
          <div>
            {x.quotas.map((q) => (
              <UiLink key={q.name} className="inc" href={paths.resources("resourcequota", { namespace: x.name, name: q.name })}>
                <Dot tone={toneOf(q.status.tone) === "ok" ? "" : toneOf(q.status.tone)} />
                <b className="mono">{q.name}</b>
                <span>{q.top && q.top.ratio !== null ? fill(d.quotaTop, { resource: q.top.resource, pct: Math.round(q.top.ratio * 100) }) : (s.status.resourcequota[q.status.code] ?? q.status.code)}</span>
              </UiLink>
            ))}
          </div>
        </Section>
      )}
      {x.policies.length > 0 && (
        <Section title={d.policies}>
          <div>
            {x.policies.map((p) => (
              <UiLink key={p.name} className="inc done" href={paths.resources("networkpolicy", { namespace: x.name, name: p.name })}>
                <Dot tone="" />
                <b className="mono">{p.name}</b>
                <span>{fill(d.policyText, { in: d.directionText[p.ingress] ?? p.ingress, out: d.directionText[p.egress] ?? p.egress })}</span>
              </UiLink>
            ))}
          </div>
        </Section>
      )}
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.labels, labels.length > 0 ? mono(labels.map(([k, v]) => `${k}=${v}`).join(", ")) : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
    </>
  );
}
