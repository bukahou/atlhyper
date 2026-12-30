/** 外面的机器上收什么写成一句；要收却读不了的各写一句 */
import type { Machine, MachineCollect, MachineRead } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill, fillCount } from "@/ui/format/template";

/** 新加一台时先选好的：系统日志警告以上、Docker 开着；应用的链路不收：没接 OpenTelemetry 的用不上，又要在本机开口 */
export const DEFAULT_COLLECT: MachineCollect = { logs: "warning", docker: true, files: [], apps: false };

/** 看 Docker 要换成大一些的程序、多跑一个，多占多少（MB）。内存是整台机器一共多用的：程序自己约三分之一，其余是 Docker 回答它时用的 */
export const DOCKER_TAKES = { memory: 150, disk: 150 };

/** 收应用的链路再多跑一个，多占多少内存（MB） */
export const APPS_TAKE = { memory: 40 };

export function collectText(c: MachineCollect, t: Translations): string {
  const s = t.ui.machines.collect.said;
  return [s.metrics, s.logs[c.logs], c.docker ? s.docker : "", c.apps ? s.apps : "", c.files.length > 0 ? fillCount(s.files, c.files.length) : ""].filter(Boolean).join(t.ui.join.list);
}

const unreadText = (r: MachineRead, t: Translations) => fill(t.ui.machines.collect.unread[r.what][r.state], { path: r.path });

/** 装的时候读不了的；改过、还没有再跑一次命令的不说：说的是旧的那一份 */
export function unreadTexts(m: Machine, t: Translations): string[] {
  return m.outdated ? [] : m.reads.map((r) => unreadText(r, t)).filter(Boolean);
}

/** 一行一条的输入框 ↔ 路径 */
export const filesOf = (text: string): string[] => text.split("\n").map((line) => line.trim()).filter(Boolean);
