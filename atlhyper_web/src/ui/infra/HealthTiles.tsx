"use client";

/**
 * 盘自己记着的健康：寿命（固态盘）或读不出的扇区（机械盘）一个圆环，下面写还能用多久、写了多少、温度。
 * 对得上分区的与「还剩多少」在同一格里，对不上的自己一格；软 RAID、ZFS 的池、内存纠错有的才有。读不到的收成一行写为什么
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { useNow } from "@/ui/hooks/useNow";
import { shortDateTime } from "@/lib/format/time";
import { fill } from "@/lib/format/template";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";
import { PlainLine } from "@/ui/primitives/FoldCard";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { arcPath } from "./Gauge";
import { findingText, lifeSpan, wearText, type DiskHealth, type HostHealth } from "./health-text";
import { Tile } from "./Tile";

const toneOf = (tone: string): Tone => (tone === "warn" || tone === "crit" ? tone : "");

export function ToneTag({ tone }: { tone: string }) {
  const { t } = useI18n();
  const shown = toneOf(tone);
  return shown ? <Tag tone={shown}>{shown === "crit" ? t.ui.infra.hardware.crit : t.ui.infra.hardware.warn}</Tag> : null;
}

/** 一块盘的健康那几行 */
export function DiskHealthRows({ d }: { d: DiskHealth }) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const s = t.ui.infra.node.health;
  const bytes = (v: number | null) => (v === null ? <span className="mut2">{s.unknown}</span> : formatBytes(v, 1));
  const spinning = d.kind === "hdd";
  const used = d.wear.usedPct;
  const tone = toneOf(d.tone);
  return (
    <>
      <div className={`dk dk-h${tone ? ` ${tone}` : ""}`}>
        <div className="dk-r">
          <svg viewBox="12 4 136 136" aria-hidden="true">
            <path className="ga-trk" d={arcPath(100, true)} />
            {!spinning && used !== null && used > 0 && <path className="ga-arc" d={arcPath(Math.min(100, used), true)} />}
            {spinning && d.pending !== null && <path className="ga-arc" d={arcPath(100, true)} />}
          </svg>
          {spinning ? <strong>{d.pending ?? s.unknown}<small>{s.bad}</small></strong> : <strong>{used === null ? s.unknown : `${Math.round(used)}%`}<small>{s.life}</small></strong>}
        </div>
        <dl>
          {!spinning && <><dt>{s.lasts}</dt><dd className={d.findings.some((f) => f.code === "wearing_out") ? "warn" : undefined}>{wearText(d.wear, s)}</dd></>}
          {(!spinning || d.writtenDayBytes !== null) && <><dt>{s.perDay}</dt><dd>{bytes(d.writtenDayBytes)}</dd></>}
          {!spinning && <><dt>{s.total}</dt><dd>{bytes(d.writtenBytes)}</dd></>}
          {spinning && d.reallocated !== null && <><dt>{s.reallocated}</dt><dd>{d.reallocated}</dd></>}
          {spinning && <><dt>{s.on}</dt><dd>{d.powerOnHours === null ? <span className="mut2">{s.unknown}</span> : lifeSpan(d.powerOnHours / 24, s)}</dd></>}
          {d.spareLeftPct !== null && <><dt>{s.spare}</dt><dd>{Math.round(d.spareLeftPct)}%</dd></>}
          <dt>{s.temp}</dt><dd>{d.celsius === null ? <span className="mut2">{s.unknown}</span> : `${Math.round(d.celsius)} °C`}</dd>
        </dl>
      </div>
      <Findings found={d.findings} />
      {d.reused && d.readAt && <p className="dk-n mut2">{fill(s.readAt, { at: shortDateTime(d.readAt, now) })}</p>}
    </>
  );
}

function Findings({ found }: { found: DiskHealth["findings"] }) {
  const { t } = useI18n();
  return found.map((f) => <p key={f.code} className={`dk-n ${f.tone}`}>{findingText(f, t)}</p>);
}

/** 对不上分区的盘、软 RAID、ZFS 的池、内存纠错：各一格 */
export function HealthTiles({ health, disks }: { health: HostHealth; disks: DiskHealth[] }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.health;
  const plain = (key: string, tone: string, name: ReactNode, about: string, text: string, found: DiskHealth["findings"]) => (
    <Tile key={key} className={`disk m-disk ${toneOf(tone)}`} title={<><b>{name}</b><small>{about}</small></>} aside={<ToneTag tone={tone} />}>
      <p className="dk-n">{text}</p>
      <Findings found={found} />
    </Tile>
  );
  return (
    <>
      {disks.map((d) => (
        <Tile key={d.device} className={`disk m-disk ${toneOf(d.tone)}`} title={<><b>{d.device}</b><small>{formatBytes(d.sizeBytes, 1)}{t.ui.join.comma}{s.only}</small>{d.model && <Hint>{d.model}</Hint>}</>} aside={<ToneTag tone={d.tone} />}>
          <DiskHealthRows d={d} />
        </Tile>
      ))}
      {health.arrays.map((a) => plain(`a-${a.name}`, a.tone, a.name, s.raid, fill(s.raidOf, { n: a.active, all: a.required }) + (a.syncedPct === undefined ? "" : t.ui.join.comma + fill(s.syncing, { pct: Math.round(a.syncedPct) })), a.findings))}
      {health.pools.map((p) => plain(`p-${p.name}`, p.tone, p.name, s.pool, p.findings.length === 0 ? s.poolOk : p.state, p.findings))}
      {health.memory && plain("memory", health.memory.tone, s.memory, "", fill(s.memoryOf, { n: health.memory.corrected, bad: health.memory.uncorrected }), health.memory.findings)}
    </>
  );
}

/** 读不到的：各写为什么、怎么才有。fix：再跑一次安装的命令那一行 */
export function HealthNotes({ health, rerun }: { health: HostHealth; rerun?: ReactNode }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.health;
  const { state, fix } = health.reader;
  const unread = health.disks.filter((d) => d.readAt === null);
  const nothing = state === "ok" && health.disks.length === 0;
  if (state === "ok" && unread.length === 0 && !nothing && !health.restUnread) return null;
  return (
    <Card className="c12">
      {state !== "ok" && <PlainLine title={s.title} action={fix === "rerun_install" ? rerun : undefined}>{s.reader[state]}{s.fix[fix] ? t.ui.join.clause + s.fix[fix] : ""}</PlainLine>}
      {nothing && <PlainLine title={s.title}>{s.none}</PlainLine>}
      {unread.length > 0 && <PlainLine title={s.unread}>{unread.map((d) => `${d.device}${t.ui.join.colon}${s.why[d.unread] ?? s.unknown}`).join(t.ui.join.clause)}</PlainLine>}
      {health.restUnread && state !== "old_station" && <PlainLine title={s.title}>{s.restUnread}</PlainLine>}
    </Card>
  );
}
