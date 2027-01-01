"use client";

/**
 * 每块盘一格：是哪一块、做什么的、还剩多少、读写、大约什么时候满。同一个分区挂在几处只有一格（别的挂载点在「?」里）。
 * 哪几块、要不要注意由后端给；节点与外面的机器同一套。盘自己记着的健康（寿命、坏扇区）写在同一格里：一块盘上有几个分区的写在头一格。
 */
import type { ReactNode } from "react";
import { formatBytes } from "@/lib/format/number";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { StaleMark } from "@/ui/states/Stale";
import { outlookText, shownVolumes, type NodeVolume } from "./disk-text";
import { arcPath } from "./Gauge";
import type { DiskHealth, HostHealth } from "./health-text";
import { DiskHealthRows, HealthNotes, HealthTiles } from "./HealthTiles";
import { Tile, Tiles } from "./Tile";
import { bytesRate, figureText } from "./units";

/** rerun：读不到、要再跑一次安装的命令时跟在后面的那一行 */
export function MachineDisks({ volumes = [], health, rerun }: { volumes?: NodeVolume[]; health?: HostHealth; rerun?: ReactNode }) {
  const shown = shownVolumes(volumes);
  const read = (health?.disks ?? []).filter((d) => d.readAt !== null);
  const at = new Map(read.map((d) => [shown.find((v) => d.mounts.includes(v.mount))?.mount, d])); // 同一块盘只在它的头一格写
  const alone = read.filter((d) => !shown.some((v) => d.mounts.includes(v.mount)));
  const extra = alone.length > 0 || (health !== undefined && (health.arrays.length > 0 || health.pools.length > 0 || health.memory !== null));
  if (shown.length === 0 && !health) return null;
  return (
    <>
      {(shown.length > 0 || extra) && (
        <div className="c12 mg">
          <StaleMark signal="metrics">
            <Tiles className="disks">
              {shown.map((v) => <DiskTile key={v.mount} v={v} health={at.get(v.mount)} />)}
              {health && extra && <HealthTiles health={health} disks={alone} />}
            </Tiles>
          </StaleMark>
        </div>
      )}
      {health && <HealthNotes health={health} rerun={rerun} />}
    </>
  );
}

function DiskTile({ v, health }: { v: NodeVolume; health?: DiskHealth }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.disks;
  const own: Tone = v.tone === "warn" || v.tone === "crit" ? v.tone : "";
  const tone: Tone = own === "crit" || health?.tone === "crit" ? "crit" : own === "warn" || health?.tone === "warn" ? "warn" : "";
  const rate = (value: number | null) => (value === null ? <span className="mut2">{s.noIO[v.ioAbsent ?? "unavailable"]}</span> : figureText(bytesRate(value)));
  const notes = [v.otherMounts.length > 0 ? fill(s.also, { mounts: v.otherMounts.join(t.ui.join.list) }) : "", v.sharesDevice ? fill(s.shares, { device: v.device }) : "", health?.model ?? ""].filter(Boolean);
  return (
    <Tile
      className={`disk m-disk${own ? ` ${own}` : ""}`}
      title={<><b>{v.mount}</b><small>{s.roles[v.role]} {formatBytes(v.totalBytes, 1)}</small>{notes.length > 0 && <Hint>{notes.map((n) => <p key={n}>{n}</p>)}</Hint>}</>}
      aside={tone && <Tag tone={tone}>{tone === "crit" ? t.ui.infra.hardware.crit : t.ui.infra.hardware.warn}</Tag>}
    >
      <div className="dk">
        <div className="dk-r">
          <svg viewBox="12 4 136 136" aria-hidden="true">
            <path className="ga-trk" d={arcPath(100, true)} />
            {v.usagePct > 0 && <path className="ga-arc" d={arcPath(v.usagePct, true)} />}
          </svg>
          <strong>{Math.round(v.usagePct)}%<small>{s.used}</small></strong>
        </div>
        <dl>
          <dt>{s.left}</dt><dd>{formatBytes(v.availBytes, 1)}</dd>
          <dt>{s.read}</dt><dd>{rate(v.readBytesPerSec)}</dd>
          <dt>{s.write}</dt><dd>{rate(v.writeBytesPerSec)}</dd>
          <dt>{s.full}</dt><dd className={v.outlook.state === "days" && own ? own : undefined}>{outlookText(v, s)}</dd>
        </dl>
      </div>
      {health && <DiskHealthRows d={health} />}
    </Tile>
  );
}
