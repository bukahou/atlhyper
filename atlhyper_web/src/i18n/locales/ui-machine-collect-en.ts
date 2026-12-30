/** 外面的机器上收什么的英文文案。形状与 ui-machine-collect-zh.ts 相同。 */
import type { machineCollectZh } from "./ui-machine-collect-zh";

export const machineCollectEn: typeof machineCollectZh = {
  title: "What to collect",
  always: "Metrics and scripts of the machine",
  alwaysHint: "CPU, memory, disks, network, temperatures; whether the timers of systemd ran and succeeded. Always collected.",
  logs: "System log",
  logsHint: "The one systemd keeps, as shown by journalctl.",
  level: { warning: "Warnings and above", all: "Everything", off: "Off" },
  docker: "Docker containers, if the machine has any",
  dockerHint: "Which ones there are, what they use, whether they stopped, and their logs. This reads the socket and the log files of Docker, which amounts to as much access as root has; leave it out if you don’t want that. It installs a larger program and runs it a second time, which takes about {memory} MB more memory and {disk} MB more disk.",
  files: "Other log files",
  filesHint: "Absolute paths, one per line; * is allowed, for example /var/log/backup/*.log. The Collector runs as a user with few rights; what it cannot read is listed on the page of the machine.",
  problems: {
    file_path: "{path} can’t be used: write an absolute path without .., and * only below a directory.",
    file_not_log: "{path} can’t be used: there are no log files under /proc, /sys and /dev.",
    too_many_files: "At most 20 log files.",
    log_level: "Pick how much of the system log to collect.",
  },
  menu: "Change what is collected",
  editTitle: "What to collect on {name}",
  save: "Save",
  savedTitle: "Changed what to collect on {name}",
  rerun: "Run this command on {name} once more for the change to take effect. It keeps the token and the address it has.",
  outdated: "run the command again",
  outdatedLine: "What to collect was changed, but the command has not been run on {name} again, so it still collects as before:",
  said: { metrics: "metrics, scripts", logs: { warning: "system log (warnings and above)", all: "system log (everything)", off: "" }, docker: "Docker containers", files: "{n} {n|log file|log files}" },
  unread: {
    timers: { ok: "", missing: "", denied: "systemd timers cannot be seen: the system bus of this machine does not allow reading them. Scripts started through atlhyper-run in cron are still seen", driver: "" },
    logs: { ok: "", missing: "No system log: this machine has no journalctl", denied: "No system log: the group systemd-journal cannot read it", driver: "" },
    docker: { ok: "", missing: "No containers seen: Docker was not running or not installed at that time. Run the command again once it is", denied: "Containers can’t be watched: there is no group docker that may use the socket", driver: "" },
    container_logs: { ok: "", missing: "", denied: "", driver: "No container logs: Docker does not write them to files on this machine (its log driver is not json-file)" },
    file: { ok: "", missing: "{path}: no such file yet at that time; it is read once there is one", denied: "{path}: no permission to read it. Let other users read it, or on Debian and Ubuntu give it to the group adm", driver: "" },
  },
};
