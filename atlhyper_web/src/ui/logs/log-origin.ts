/** 外面的机器的日志：只看哪一个来源的，与那个来源一条都没有时为什么 */
import type { Machine, MachineLogEntry } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { lackNames, unreadTexts } from "@/ui/machines/collect-text";

export const LOG_SOURCES = ["journal", "container", "file"] as const satisfies readonly MachineLogEntry["source"][];

/** origin 为空 = 这一种来源的全部 */
export type Origin = { source: MachineLogEntry["source"]; origin: string };

const READS = { journal: ["logs"], container: ["docker", "container_logs"], file: ["file"] } as const;

/** 一条都没有是哪一种：没有选要收（canAdd，后面放按钮）、读不了、看不到 Docker，还是收着、这段时间它没有输出 */
export function noLogsFrom(m: Machine, { source }: Origin, t: Translations): { text: string; canAdd: boolean } {
  const s = t.ui.machines.logs.none;
  const lack = ({ journal: "logs", container: "docker", file: null } as const)[source];
  if (lack && m.lacks.collect.includes(lack)) return { text: t.ui.machines.collect.mac.collectTitle + t.ui.join.colon + lackNames([lack], t), canAdd: false };
  const chosen = { journal: m.collect.logs !== "off", container: m.collect.docker, file: m.collect.files.length > 0 }[source];
  if (!chosen) return { text: s.off[source], canAdd: true };
  const kinds: readonly string[] = READS[source];
  const unread = unreadTexts({ ...m, reads: m.reads.filter((r) => kinds.includes(r.what) && r.state !== "ok") }, t);
  if (unread.length > 0) return { text: unread.join(" "), canAdd: false };
  if (source === "container" && m.docker !== "ok" && t.ui.machines.containers.line[m.docker]) return { text: t.ui.machines.containers.line[m.docker], canAdd: false };
  return { text: source === "journal" && m.collect.logs === "warning" ? s.quietWarnings : s.quiet, canAdd: false };
}
