/** 外面的机器上收什么写成一句；要收却读不了的各写一句 */
import type { Machine, MachineCollect, MachineRead } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill, fillCount } from "@/ui/format/template";

/** 新加一台时先选好的：系统日志警告以上、Docker 开着；应用的链路不收：没接 OpenTelemetry 的用不上，又要在本机开口 */
export const DEFAULT_COLLECT: MachineCollect = { logs: "warning", docker: true, files: [], apps: false };

/** 看 Docker 时整台机器一共多用多少内存（MB）：绝大部分是 Docker 回答它时用的 */
export const DOCKER_TAKES = { memory: 120 };

export function collectText(c: MachineCollect, t: Translations): string {
  const s = t.ui.machines.collect.said;
  return [s.metrics, s.logs[c.logs], c.docker ? s.docker : "", c.apps ? s.apps : "", c.files.length > 0 ? fillCount(s.files, c.files.length) : ""].filter(Boolean).join(t.ui.join.list);
}

const unreadText = (r: MachineRead, t: Translations) => fill(t.ui.machines.collect.unread[r.what][r.state], { path: r.path });

/** 要收却读不了的（what：只要这一样）；改过、还没有换上的不说：说的是旧的那一份。要再跑一次命令时只说等着准许的那几个：别的跑过之后多半就好了 */
export function unreadTexts(m: Machine, t: Translations, what?: MachineRead["what"]): string[] {
  if (m.switching) return [];
  return m.reads.filter((r) => (!what || r.what === what) && (!m.outdated || r.state === "not_allowed")).map((r) => unreadText(r, t)).filter(Boolean);
}

/** 新加了文件：那台机器只读装的时候点名的，要再跑一次命令 */
export const addsFiles = (before: string[], after: string[]): boolean => after.some((file) => !before.includes(file));

/** 一行一条的输入框 ↔ 路径 */
export const filesOf = (text: string): string[] => text.split("\n").map((line) => line.trim()).filter(Boolean);
