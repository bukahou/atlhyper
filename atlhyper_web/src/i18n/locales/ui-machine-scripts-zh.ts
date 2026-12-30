/** 外面的机器上的脚本：详情页那张表、列表里的一栏。日文在 ui-machine-scripts-ja.ts，英文在 ui-machine-scripts-en.ts。 */
import type { MachineScript } from "@/api/machines";

export const machineScriptsZh = {
  title: "脚本",
  openLogs: "看它的日志",
  /** 旁边的一句：几个、几个失败、几个没按时跑 */
  count: "{n} 个",
  failed: "{n} 个失败",
  late: "{n} 个没按时跑",
  /** 列表里的那一栏 */
  allGood: "{n} 个都正常",
  none: "没有",
  cols: { script: "脚本", how: "怎么跑", last: "上一次", took: "用了", usual: "平时", state: "状态", more: "" },
  kind: { timer: "systemd 定时器", cron: "cron" } satisfies Record<MachineScript["kind"], string>,
  asUser: "用户 {user}",
  empty: "还没有看到你自己的脚本。systemd 定时器不用改，装好就会出现；cron 里的照下面加一句。",
  oldInstall: "这台机器上装的是早先的一版，要再跑一次命令才看得到脚本。命令在上面。",
  oldInstallAsk: "这台机器上装的是早先的一版，要再跑一次命令才看得到脚本。命令由管理员来拿。",
  builtin: "系统自带的定时器 {n} 个，都没有失败",
  builtinTag: "系统自带",
  how: "cron 里的脚本要出现在这里：在那一行的命令前面加上这一句，名字自己起，脚本本身不用改。",
  howUser: "不是 root 跑的，先在那台机器上跑一次：",
  every: "约每 {time}",
  everyTook: "约每 {time}，用 {usual}",
  tookOnly: "用 {usual}",
  runs: "看到过 {n} 次",
  state: { failed: "失败", late: "晚了 {time}", running: "正在跑", ok: "成功", paused: "定时器停着", unknown: "跑过，不知道成没成", never: "还没有看到它跑过" } satisfies Record<MachineScript["state"], string>,
  failedCode: "失败，退出码 {code}",
  /** 不判它没按时跑是为什么；没有要说的为空 */
  judging: {
    on: "",
    few_runs: "跑过的次数还不够，说不出多久一次",
    irregular: "隔的时间忽长忽短，不判它没按时跑",
    rare: "隔得太久，不判它没按时跑",
    first_day: "还没看满一天，先不判它没按时跑",
    first_weekend: "头一个周末先不判，周末可能本来就不跑",
    paused: "",
  quiet: "",
    builtin: "",
    no_reading: "",
  } satisfies Record<MachineScript["judging"], string>,
  quiet: "不提醒",
  menu: "管理脚本 {name}",
  turnQuiet: "不再提醒这个脚本",
  turnLoud: "重新提醒这个脚本",
  nowQuiet: "记下了：{name} 失败、没按时跑都只在这里写，不通知",
  nowLoud: "记下了：{name} 失败、没按时跑时会通知",
};
