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
  dockerHint: "Which ones there are, what they use, whether they stopped, and their logs. This reads the socket and the log files of Docker, which amounts to as much access as root has; leave it out if you don’t want that. When it is added later, the command has to be run on that machine once more, because only that can give this access. Takes about {memory} MB more memory, including what Docker itself uses to answer it.",
  apps: "Traces of applications (OpenTelemetry)",
  appsHint: "Only useful for applications that use OpenTelemetry. Opens ports on this machine (4318 and 4317, or others when those are taken); what applications send there shows up as services, traces, errors and their own logs. Only this machine and the containers on it can connect, nothing is opened to the outside.",
  files: "Other log files",
  filesHint: "Absolute paths, one per line; * is allowed, for example /var/log/backup/*.log. It runs as a user with few rights; what it cannot read is listed on the page of the machine. For a file added after the installation, run the command on that machine again: it only reads the files that were chosen when the command ran. A file taken out is no longer read right away.",
  problems: {
    file_path: "{path} can’t be used: write an absolute path without .., and * only below a directory.",
    file_not_log: "{path} can’t be used: there are no log files under /proc, /sys and /dev.",
    too_many_files: "At most 20 log files.",
    log_level: "Pick how much of the system log to collect.",
  },
  menu: "Change what is collected",
  /** 没有权限改的人看到的，代替那个按钮 */
  askCommand: "An administrator can get the command.",
  askAdmin: "Ask an administrator to add it.",
  editTitle: "What to collect on {name}",
  save: "Save",
  savedTitle: "Changed what to collect on {name}",
  rerun: "Run this command on {name} once more for the change to take effect. It keeps the token and the address it has.",
  switching: "No command needed: {name} picks this up by itself within a minute, or once it is on again. If something needs more access than it has, the page of the machine says so and shows the command.",
  addedFiles: "Run this command on {name} again to have the added files read: it only reads the files that were chosen when the command ran, whatever AtlHyper says. Everything else takes effect by itself within a minute.",
  switchingLine: "What to collect was just changed. {name} picks it up by itself within a minute, without a command; until then it collects as before.",
  permission: "Not everything chosen now has been allowed on {name} yet, or something allowed is no longer needed. Run the command again:",
  officialPrograms: "{name} still runs what was installed earlier: several programs and services. That keeps working. Running the command again replaces them with the one program used now, which takes less memory and picks up changes by itself. What has not been sent yet is taken over and not lost.",
  outdated: "run the command again",
  outdatedLine: "What to collect was changed, but the command has not been run on {name} again, so it still collects as before:",
  /** 最早那一版装的：没有脚本这几样 */
  oldInstall: "{name} runs an earlier version that only sends the metrics of the machine. Run the command again to see scripts, containers and logs:",
  said: { metrics: "metrics, scripts", logs: { warning: "system log (warnings and above)", all: "system log (everything)", off: "" }, docker: "Docker containers", apps: "traces of applications", files: "{n} {n|log file|log files}" },
  unread: {
    timers: { ok: "", missing: "", denied: "systemd timers cannot be seen: the system bus of this machine does not allow reading them. Scripts started through atlhyper-run in cron are still seen", not_allowed: "", driver: "" },
    logs: { ok: "", missing: "No system log: this machine has no journalctl", denied: "No system log: the group systemd-journal cannot read it", not_allowed: "", driver: "" },
    docker: { ok: "", missing: "No containers seen: Docker is not running or not installed", denied: "Containers can’t be watched: there is no group docker that may use the socket", not_allowed: "", driver: "" },
    container_logs: { ok: "", missing: "", denied: "", not_allowed: "", driver: "No container logs: Docker does not write them to files on this machine (its log driver is not json-file)" },
    apps: { ok: "", missing: "", denied: "No traces of applications: no port could be opened on that machine, 4318, 14318 and 24318 (or 4317, 14317 and 24317) are all in use", not_allowed: "", driver: "" },
    file: { ok: "", missing: "{path}: no such file yet; it is read once there is one", denied: "{path}: no permission to read it. Let other users read it, or on Debian and Ubuntu give it to the group adm", not_allowed: "{path}: not collected yet. Run the command on that machine again; it only reads the files that were chosen when the command ran", driver: "" },
  },
};
