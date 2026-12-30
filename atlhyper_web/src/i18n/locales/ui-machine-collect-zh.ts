/** 外面的机器上收什么：加一台、改收什么、机器页与设置里写的。日文在 ui-machine-collect-ja.ts，英文在 ui-machine-collect-en.ts。 */
import type { MachineCollect, MachineRead } from "@/api/machines";

export const machineCollectZh = {
  title: "收什么",
  always: "机器的指标与脚本",
  alwaysHint: "CPU、内存、磁盘、网卡、温度；systemd 定时器跑没跑、成没成。一直收。",
  logs: "系统日志",
  logsHint: "systemd 收着的那一份（journalctl 看到的）。",
  level: { warning: "警告以上", all: "全部", off: "不收" } satisfies Record<MachineCollect["logs"], string>,
  docker: "Docker 容器（机器上有的话）",
  dockerHint: "有哪些、用了多少、停没停、它们的日志。要读 Docker 的套接字和日志文件，等于给了它和 root 一样大的权限，不放心就去掉。会换成大一些的程序、多跑一个，连 Docker 自己多用的一起，多占约 {memory} MB 内存、{disk} MB 磁盘。",
  apps: "应用的链路（OpenTelemetry）",
  appsHint: "应用接了 OpenTelemetry 的才用得上：在这台机器上开一个口（4318 与 4317，让人占了会换一个），应用往那里送，服务、链路、错误和应用自己的日志就看得到。只有这台机器和它上面的容器连得到，不对外。会多跑一个程序，约 {memory} MB 内存。",
  files: "另外的日志文件",
  filesHint: "写绝对路径，一行一条，可以带 *，例如 /var/log/backup/*.log。采集器用的是低权限用户，它读不了的会在机器页上写出来。",
  problems: {
    file_path: "{path} 不行：要写绝对路径，不能有 .. ，* 只能写在目录下面。",
    file_not_log: "{path} 不行：/proc、/sys、/dev 下面的不是日志文件。",
    too_many_files: "日志文件最多写 20 条。",
    log_level: "系统日志收到哪一级没有选对。",
  } as Record<string, string>,
  menu: "改收什么",
  /** 没有权限改的人看到的，代替那个按钮 */
  askCommand: "命令请管理员来拿。",
  askAdmin: "要加上，请管理员来改。",
  editTitle: "{name} 收什么",
  save: "保存",
  savedTitle: "{name} 收什么改好了",
  /** 保存之后：在那台机器上再跑一次才照新的来 */
  rerun: "在 {name} 上再跑一次这条命令，才照新的收。令牌和地址用它原来的，不用再填。",
  outdated: "要再跑一次命令",
  outdatedLine: "收什么改过，{name} 上还没有再跑一次命令，现在还照原来的收：",
  /** 最早那一版装的：没有脚本这几样 */
  oldInstall: "{name} 上装的是早先的一版，只有机器的指标。要再跑一次命令，才看得到脚本、容器和日志：",
  /** 一句话写收着什么 */
  said: { metrics: "指标、脚本", logs: { warning: "系统日志（警告以上）", all: "系统日志（全部）", off: "" } satisfies Record<MachineCollect["logs"], string>, docker: "Docker 容器", apps: "应用的链路", files: "{n} 条日志文件" },
  /** 读不了的 */
  unread: {
    timers: { ok: "", missing: "", denied: "systemd 定时器看不到：这台机器的系统总线不让读。cron 里加了 atlhyper-run 的照样看得到", driver: "" },
    logs: { ok: "", missing: "系统日志收不了：这台机器上没有 journalctl", denied: "系统日志收不了：systemd-journal 这个组读不了", driver: "" },
    docker: { ok: "", missing: "没有看到容器：装的时候 Docker 没有在跑，或没有装。起来以后再跑一次命令", denied: "看不了容器：没有能用 Docker 套接字的 docker 组", driver: "" },
    container_logs: { ok: "", missing: "", denied: "", driver: "容器的日志收不了：这台机器的 Docker 不把日志写成文件（日志驱动不是 json-file）" },
    apps: { ok: "", missing: "", denied: "应用的链路收不了：口没有开起来。在那台机器上看 journalctl -u atlhyper-machine-apps，处理好以后再跑一次命令", driver: "" },
    file: { ok: "", missing: "{path}：装的时候还没有这个文件，有了就会读", denied: "{path}：没有权限读。让别的用户也读得到，或在 Debian、Ubuntu 上归到 adm 组", driver: "" },
  } satisfies Record<MachineRead["what"], Record<MachineRead["state"], string>>,
};
