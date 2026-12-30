/** 外面的机器的日志：日志页按机器看、机器页上最近的几条。日文在 ui-machine-logs-ja.ts，英文在 ui-machine-logs-en.ts。 */
import type { MachineLogEntry } from "@/api/machines";

export const machineLogsZh = {
  of: { label: "看哪里的日志", cluster: "集群里的应用", machine: "机器 {name}", failed: "外面的机器有哪几台没取到" },
  desc: "{name} 自己的日志：系统日志、Docker 容器的、点名的文件。它不在集群里，所以没有服务名和链路。",
  sources: { journal: "系统日志", container: "Docker 容器", file: "日志文件" } satisfies Record<MachineLogEntry["source"], string>,
  all: "全部",
  identifier: "程序",
  stream: "输出",
  open: "看日志",
  refresh: "刷新",
  shown: "到 {to} 为止共 {n} 条",
  dropped: "最近一小时有 {n} 行（{size}）没有存下来：一台机器每分钟最多存 {limit}。",
  recent: {
    title: "最近的错误日志",
    count: "24 小时里 {n} 条",
    all: "看全部日志",
    empty: "24 小时里没有错误日志。",
    off: "这台机器没有选要收日志。在「改收什么」里加上，再跑一次命令。",
  },
};
