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
  recent: {
    title: "Recent error logs",
    count: "{n} in 24 hours",
    all: "All logs",
    empty: "No error logs in the last 24 hours.",
    off: "No logs are collected on this machine. Add them under “Change what is collected”, then run the command again.",
  },
};
