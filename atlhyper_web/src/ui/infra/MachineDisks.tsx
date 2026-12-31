"use client";

/**
 * 每块盘一格：是哪一块、做什么的、还剩多少、读写、大约什么时候满。同一个分区挂在几处只有一格（别的挂载点在「?」里）。
 * 哪几块、要不要注意由后端给；节点与外面的机器同一套。
 */
import { formatBytes } from "@/lib/format";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Tag, type Tone } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { StaleMark } from "@/ui/states/Stale";
import { outlookText, shownVolumes, type NodeVolume } from "./disk-text";
import { arcPath } from "./Gauge";
import { Tile, Tiles } from "./Tile";
import { bytesRate, figureText } from "./units";

export function MachineDisks({ volumes = [] }: { volumes?: NodeVolume[] }) {
  const shown = shownVolumes(volumes);
  if (shown.length === 0) return null;
  return (
    <div className="c12 mg">
      <StaleMark signal="metrics">
        <Tiles className="disks">{shown.map((v) => <DiskTile key={v.mount} v={v} />)}</Tiles>
      </StaleMark>
    </div>
  );
}

function DiskTile({ v }: { v: NodeVolume }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.disks;
  const tone: Tone = v.tone === "warn" || v.tone === "crit" ? v.tone : "";
  const rate = (value: number | null) => (value === null ? <span className="mut2">{s.noIO[v.ioAbsent ?? "unavailable"]}</span> : figureText(bytesRate(value)));
  const notes = [v.otherMounts.length > 0 ? fill(s.also, { mounts: v.otherMounts.join(t.ui.join.list) }) : "", v.sharesDevice ? fill(s.shares, { device: v.device }) : ""].filter(Boolean);
  return (
    <Tile
      className={`disk m-disk${tone ? ` ${tone}` : ""}`}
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
          <dt>{s.full}</dt><dd className={v.outlook.state === "days" && tone ? tone : undefined}>{outlookText(v, s)}</dd>
        </dl>
      </div>
    </Tile>
  );
}
