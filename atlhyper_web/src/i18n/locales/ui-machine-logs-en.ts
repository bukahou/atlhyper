/** 外面的机器的日志的英文文案。中文在 ui-machine-logs-zh.ts。 */
import type { machineLogsZh } from "./ui-machine-logs-zh";

export const machineLogsEn: typeof machineLogsZh = {
  of: { label: "Whose logs to show", cluster: "Applications in the cluster", machine: "Machine {name}", failed: "The machines outside the cluster could not be loaded" },
  desc: "The logs of {name} itself: the system log, Docker containers and the files you named. It is outside the cluster, so there are no service names or traces.",
  sources: { journal: "System log", container: "Docker container", file: "Log file" },
  all: "all",
  identifier: "Program",
  stream: "Output",
  open: "Logs",
  refresh: "Refresh",
  shown: "{n} up to {to}",
  dropped: "{n} lines ({size}) were not kept in the last hour: at most {limit} per machine and minute.",
  /** 只看一个来源、一条都没有时：没有选、收着但没有输出 */
  none: {
    off: { journal: "The system log is not collected on this machine.", container: "Docker is not collected on this machine, so there are no logs of containers.", file: "No log files were chosen on this machine." },
    quiet: "It is collected, but wrote nothing in this period. Logs from before the installation are not fetched.",
    quietWarnings: "It is collected, but there is nothing in this period: only warnings and above are taken from the system log, so runs that went well leave nothing. Logs from before the installation are not fetched.",
  },
  recent: {
    title: "Recent error logs",
    count: "{n} in 24 hours",
    all: "All logs",
    empty: "No error logs in the last 24 hours.",
    off: "No logs are collected on this machine.",
  },
};
