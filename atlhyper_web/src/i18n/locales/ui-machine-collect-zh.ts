/** 外面的机器上收什么：加一台、改收什么、机器页与设置里写的。日文在 ui-machine-collect-ja.ts，英文在 ui-machine-collect-en.ts。 */
import type { MachineCollect, MachineLack, MachineRead } from "@/api/machines";

export const machineCollectZh = {
  title: "收什么",
  always: "机器的指标与脚本",
  alwaysHint: "CPU、内存、磁盘、网卡、温度；systemd 定时器跑没跑、成没成。一直收。",
  logs: "系统日志",
  logsHint: "systemd 收着的那一份（journalctl 看到的）。",
  level: { warning: "警告以上", all: "全部", off: "不收" } satisfies Record<MachineCollect["logs"], string>,
  docker: "Docker 容器（机器上有的话）",
  dockerHint: "有哪些、用了多少、停没停、它们的日志。要读 Docker 的套接字和日志文件，等于给了它和 root 一样大的权限，不放心就去掉。装好以后才勾上的，要在那台机器上再跑一次命令，权限才给得了。连 Docker 自己多用的一起，多占约 {memory} MB 内存。",
  apps: "应用的链路（OpenTelemetry）",
  appsHint: "应用接了 OpenTelemetry 的才用得上：在这台机器上开一个口（4318 与 4317，让人占了会换一个），应用往那里送，服务、链路、错误和应用自己的日志就看得到。只有这台机器和它上面的容器连得到，不对外。",
  programs: "每个程序用了多少",
  programsHint: "看得到是哪些程序在用 CPU、内存、磁盘。只取程序的名字，命令后面的参数一个字都不取；「查看者」以上才看得到。去掉以后，那台机器上就不再读。",
  files: "另外的日志文件",
  filesHint: "写绝对路径，一行一条，可以带 *，例如 /var/log/backup/*.log。它用的是低权限用户，读不了的会在机器页上写出来。装好以后才加的，要在那台机器上再跑一次命令才会读：它只读跑命令时点名的文件。点名之前就在文件里的不送，从那一刻起写的才送。去掉的马上就不读。",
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
  /** 保存之后：那台机器自己会换上，不用跑命令 */
  switching: "不用再跑命令：{name} 一分钟内自己换上；它现在关着的话，开机以后换。要多给权限才收得到的，机器页上会写出来，并给出命令。",
  /** 保存之后，里面有新加的文件：那台机器只读跑命令时点名的 */
  addedFiles: "新加的文件，要在 {name} 上再跑一次这条命令才会读：它只读跑命令时点名的文件，主控说了不算。别的改动一分钟内自己换上，不用等。",
  /** 保存过、它还没有说换上了 */
  switchingLine: "收什么刚改过，{name} 一分钟内自己换上，不用跑命令。现在还照原来的收。",
  /** 再跑一次命令是为了给权限，或收回用不着的 */
  permission: "现在选的，{name} 上还没有全准许，或给过的有一样用不着了，要再跑一次命令：",
  /** 还是早先那种装法 */
  officialPrograms: "{name} 上还是早先的装法（几个程序、几个服务），照样能用。再跑一次命令就换成现在的一个程序：更省内存，以后改收什么也不用再跑命令。存着没送完的接着送，不会丢。",
  outdated: "要再跑一次命令",
  outdatedLine: "收什么改过，{name} 上还没有再跑一次命令，现在还照原来的收：",
  /** 最早那一版装的：没有脚本这几样 */
  oldInstall: "{name} 上装的是早先的一版，只有机器的指标。要再跑一次命令，才看得到脚本、容器和日志：",
  /** 一句话写收着什么 */
  said: { metricsOnly: "指标", metrics: "指标、脚本", programs: "每个程序用了多少", logs: { warning: "系统日志（警告以上）", all: "系统日志（全部）", off: "" } satisfies Record<MachineCollect["logs"], string>, docker: "Docker 容器", apps: "应用的链路", files: "{n} 条日志文件" },
  /** 那台是 Mac：系统上没有的，不是断了、也不是没有权限 */
  mac: {
    tag: "Mac 上收不了",
    always: "机器的指标",
    collectTitle: "Mac 上收不了",
    collectLine: "{what}。选了也没关系，指标和点名的日志文件照收。",
    measuresTitle: "Mac 上没有这几项",
    judged: "{what}。内存和处理器温度只写读数，不判高不高：macOS 平时就把内存用到九成，满载时温度由系统自己管。",
    filesHint: "Mac 的「文稿」「桌面」「下载」和外接盘里的，macOS 默认不让后台程序读：日志放到 /Users/Shared 下面最省事。",
    denied: "{path}：没有权限读。让别的用户也读得到，或把日志放到 /Users/Shared 下面。在「文稿」「桌面」「下载」或外接盘里的，要到那台 Mac 的「系统设置 → 隐私与安全性 → 完全磁盘访问权限」里加上 /opt/atlhyper-machine/bin/atlhyper-agent。同一个文件另有名字（硬链接）的不读",
    names: { scripts: "脚本", logs: "系统日志", docker: "Docker 容器", apps: "应用的链路", memPressure: "内存压力", diskBusy: "磁盘忙着的时间", ioWait: "处理器等磁盘的时间", nicDrops: "网卡断过几次" } satisfies Record<MachineLack, string>,
  },
  /** 读不了的 */
  unread: {
    timers: { ok: "", missing: "", denied: "systemd 定时器看不到：这台机器的系统总线不让读。cron 里加了 atlhyper-run 的照样看得到", not_allowed: "", driver: "", unsupported: "" },
    logs: { ok: "", missing: "系统日志收不了：这台机器上没有 journalctl", denied: "系统日志收不了：systemd-journal 这个组读不了", not_allowed: "", driver: "", unsupported: "" },
    docker: { ok: "", missing: "没有看到容器：Docker 没有在跑，或没有装", denied: "看不了容器：没有能用 Docker 套接字的 docker 组", not_allowed: "", driver: "", unsupported: "" },
    container_logs: { ok: "", missing: "", denied: "", not_allowed: "", driver: "容器的日志收不了：这台机器的 Docker 不把日志写成文件（日志驱动不是 json-file）", unsupported: "" },
    apps: { ok: "", missing: "", denied: "应用的链路收不了：在那台机器上开不了口，4318、14318、24318（或 4317、14317、24317）都让人占了", not_allowed: "", driver: "", unsupported: "" },
    file: { ok: "", missing: "{path}：还没有这个文件，有了就会读", denied: "{path}：没有权限读。让别的用户也读得到，或在 Debian、Ubuntu 上归到 adm 组", not_allowed: "{path}：还没有收，要在那台机器上再跑一次命令。它只读跑命令时点名的文件", driver: "", unsupported: "" },
  } satisfies Record<MachineRead["what"], Record<MachineRead["state"], string>>,
};
