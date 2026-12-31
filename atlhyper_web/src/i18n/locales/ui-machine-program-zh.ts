/** 外面的机器上的程序（AtlHyper Agent）：是哪一版、从网页更新。日文在 ui-machine-program-ja.ts，英文在 ui-machine-program-en.ts。 */
import type { components } from "@/types/api.gen";

type Program = components["schemas"]["MachineProgram"];
type Update = components["schemas"]["MachineUpdate"];

export const machineProgramZh = {
  title: "AtlHyper Agent",
  /** Agent 自己现在用着多少内存 */
  memory: "用着 {size} 内存",
  /** 早先那种装法：几个官方程序 */
  official: "早先的装法",
  state: {
    current: "与主控带着的一样",
    web: "有新的：{version}",
    by_command: "有新的：{version}，要到机器上跑命令",
    newer: "比主控带着的 {version} 还新",
    unknown: "说不出新旧",
  } satisfies Record<Program["state"], string>,
  /** 有新的，为什么不能从网页更新；后面跟着一条命令 */
  why: {
    "": "",
    unsigned: "主控带着的 {version} 没有签名，不能从网页更新。要换上它，在 {name} 上跑这一条：",
    no_updater: "{name} 装的时候还没有「从网页更新」这一样。在它上面再跑一次这一条，以后就能在这里点：",
    turned_off: "{name} 安装时关掉了从网页更新。要换上 {version}，在它上面跑这一条；后面加上 --remote-updates 就重新打开：",
  } satisfies Record<Program["why"], string>,
  askCommand: "请管理员在那台机器上再跑一次命令。",
  phase: {
    queued: "等前面的几台换完",
    asked: "已经叫它换，一分钟内开始",
    downloading: "正在下载 {version}",
    replacing: "换上了 {version}，正在看成不成",
    done: "{ago}换成了 {version}",
    failed: "没有换成 {version}，用着的还是 {from}",
  } satisfies Record<Update["phase"], string>,
  failedLine: "{ago}没有换成 {version}：{reason}用着的还是 {from}。",
  reason: {
    "": "",
    download: "从主控下载不下来。",
    no_space: "那台机器上的磁盘不够。",
    unsigned: "主控给的这一版没有签名。",
    signature: "签名对不上，不是我们发布的那一份。",
    older: "主控给的不比装着的新。",
    platform: "主控给的不是给这种机器用的。",
    damaged: "下载来的与发布的对不上。",
    unproven: "装着的是本地构建的，比不了新旧。在那台机器上再跑一次命令。",
    updater_silent: "那台机器上负责换的服务没有动。在它上面再跑一次命令，或看 journalctl -u atlhyper-machine-update。",
    replace: "换上去的时候出错了。在那台机器上看 journalctl -u atlhyper-machine-update。",
    exited: "新的一起来就退出，已经自动换回来。",
    not_reaching: "新的起来以后，三分钟内没有把指标送到，已经自动换回来。",
    interrupted: "换到一半机器停了，起来以后换回来了。",
    no_answer: "等不到那台机器说怎样了，它可能关机、断网了。",
  } satisfies Record<Update["reason"], string>,
  update: "更新",
  updateAll: "更新全部（{n} 台）",
  one: { title: "把 {name} 上的 Agent 换成 {version}？", confirm: "更新" },
  all: { title: "更新这 {n} 台上的 Agent？", lead: "一台成了再换下一台，有一台没有换成就停下。", confirm: "更新全部" },
  body: "机器自己下载、核对签名、换上，中间停几秒，没有送完的数据都留着。三分钟内没有把指标送到，就自动换回现在这一版。",
  started: "已经叫 {name} 换了",
  startedAll: "排上了 {n} 台",
  carried: "主控带着的 Agent 是 {version}",
  carriedAt: "主控带着的 Agent 是 {version}（{date}）",
  carriedNone: "这个主控没有带着机器用的 Agent，不能更新。",
  unsigned: "这一版没有签名，不能从网页更新，请到机器上跑命令。",
  auto: "自动更新",
  autoHint: "主控升级之后，机器自己一台一台换。",
  running: "正在一台一台换，还有 {n} 台。",
  stopped: "没有换成的：{names}。后面的没有接着换，看过原因再点。",
};
