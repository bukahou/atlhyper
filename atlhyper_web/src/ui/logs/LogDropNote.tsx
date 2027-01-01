"use client";

/** 一台外面的机器日志写得太多、最近一小时有没存下来的：有多少、上限是多少。没有的不占地方 */
import type { MachineDetail } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { formatBytes, grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { Note } from "@/ui/primitives/layout";

export function LogDropNote({ drop }: { drop: MachineDetail["logDrop"] | undefined }) {
  const s = useI18n().t.ui.machines.logs;
  if (!drop) return null;
  return <Note tone="warn">{fill(s.dropped, { n: grouped(drop.lines), size: formatBytes(drop.bytes, 1), limit: formatBytes(drop.bytesPerMinute, 0) })}</Note>;
}
