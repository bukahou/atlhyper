/** 不在 K8s 里的机器（基础设施里的表、加一台、一台的详情、设置里的登记）的中文文案。日文在 ui-machines-ja.ts，英文在 ui-machines-en.ts。 */
import type { MachineList } from "@/api/machines";
import { machineAppsZh } from "./ui-machine-apps-zh";
import { machineCollectZh } from "./ui-machine-collect-zh";
import { machineContainersZh } from "./ui-machine-containers-zh";
import { machineLogsZh } from "./ui-machine-logs-zh";
import { machineProgramZh } from "./ui-machine-program-zh";
import { machineScriptsZh } from "./ui-machine-scripts-zh";

export const machinesZh = {
  title: "不在集群里的机器",
  count: "{n} 台",
  countSilent: "{n} 台 · {silent} 台没有声音",
  add: "加一台机器",
  empty: "虚拟机、裸机、开发机也可以放进来一起看：在那台机器上跑一条命令，就有它的 CPU、内存、磁盘、网卡和温度。",
  noReading: "—",
  cols: { machine: "机器", os: "系统", cpu: "CPU", memory: "内存", disk: "磁盘", status: "状态" },
  scripts: machineScriptsZh,
  containers: machineContainersZh,
  logs: machineLogsZh,
  collect: machineCollectZh,
  apps: machineAppsZh,
  program: machineProgramZh,
  state: {
    waiting: "还没有收到过数据",
    ok: "正常 · {ago}",
    /** 有要看的：label 是内存吃紧、磁盘这些 */
    look: "{label} · {ago}",
    silent: "{span}没有声音",
    off: "关着 · 平时会关机",
    unknown: "现在说不出",
  },
  /** 这个集群现在接不了外面的机器，或接得慢 */
  intake: {
    ready: "",
    station_offline: "这个集群的 Station 现在没有连着主控：外面的机器的数据先存在各自那边，连上以后补传。这段时间说不出它们有没有声音。",
    station_outdated: "这个集群的 Station 是旧版，还不会收外面的机器的数据。先升级 Station，再加机器。",
    no_telemetry: "这个集群的 Station 没有带存指标的库，外面的机器的数据没有地方放。",
  } satisfies Record<MachineList["intake"], string>,
  form: {
    title: "加一台机器",
    name: "名字",
    nameHint: "小写字母、数字、- 和 .，首尾是字母或数字，最长 63 个字符",
    cluster: "归在哪个集群下面看",
    sometimesOff: "这台机器平时会关机",
    sometimesOffHint: "勾上之后，没有声音只记下来，不通知。",
    next: "下一步",
    problems: {
      invalid: "名字只能有小写字母、数字、- 和 .，首尾是字母或数字，最长 63 个字符。",
      taken: "已经有叫这个名字的机器或节点了，换一个。",
      too_many: "这个集群接的机器已经到上限了。",
    } as Record<string, string>,
    failed: "没有加上，再试一次。",
  },
  install: {
    title: "在 {name} 上装",
    address: "主控的地址",
    addressOpened: "就是你现在打开网页用的这个，那台机器要连得到它。可以改。",
    addressSet: "主控配置里写着的对外地址，那台机器要连得到它。可以改。",
    addressInvalid: "要写成 https://atlhyper.example.com 或 http://192.0.2.10:8080 这样。",
    ownComputer: "{address} 在那台机器上指的是它自己，连不到这里。换成它连得到的地址：主控在内网里的 IP 加端口，或域名。",
    plain: "这个地址没有加密：令牌和指标在路上看得到。只在信得过的内网里这样用，或换成 https:// 开头的。",
    run: "登进 {name}，跑这一条，装上 AtlHyper Agent（要 sudo）。里面的令牌只显示这一次，关掉就看不到了，可以再换一枚。",
    copyFailed: "复制不了，自己选中复制。",
    waiting: "还没有收到 {name} 的数据，装好之后一分钟内会变。",
    waitingAgain: "跑完新的命令之后，{name} 的数据才会继续来。",
    received: "收到了：{os}，{cores} 核 {memory}。",
    /** 数据到了，系统与大小要等下一份快照 */
    receivedFirst: "收到了，正在读它的系统与大小。",
    what: "装的是 AtlHyper Agent：一个程序、一个服务，从上面这个地址下载，约 {download} MB。大约占 {memory} MB 内存、{disk} MB 磁盘；对外不开任何端口。机器上原来就有的 node-exporter、采集器不用，也不动。要用 systemd 的 Linux，x86_64 或 arm64。",
    remove: "想拿掉，在那台机器上跑：",
    open: "打开这台机器",
  },
  menu: {
    open: "管理 {name}",
    rotate: "换一枚令牌",
    markOff: "平时会关机：不通知",
    markOn: "一直开着：没有声音要通知",
    revoke: "吊销并拿掉",
  },
  rotate: {
    title: "给 {name} 换一枚令牌",
    body: "旧的当场作废。换好以后要在 {name} 上跑一次新的命令，在那之前它的数据送不进来，也不会补传。",
    confirm: "换令牌",
  },
  revoke: {
    title: "吊销 {name} 并拿掉",
    body: "它的令牌当场作废，数据送不进来，这里也不再列它；已经存下的指标按原来的期限留着。那台机器上的 AtlHyper Agent 还在，要拿掉就在那台机器上跑（只拿掉它，别的不动）：",
    confirm: "吊销并拿掉",
  },
  marked: { on: "记下了：{name} 平时会关机，没有声音不通知", off: "记下了：{name} 没有声音时会通知" },
  revoked: "{name} 已经吊销并拿掉",
  failed: "没有做成，再试一次",
  settings: {
    title: "外面的机器",
    lead: "不在 K8s 里的机器，每台一枚令牌，只能送它自己的数据，看不到任何东西。",
    empty: "还没有。",
    cluster: "集群",
    cols: { machine: "机器", token: "登记与令牌", last: "最近一次数据", more: "" },
    added: "{date} 登记",
    addedBy: "{date} 由 {who} 登记",
    rotated: "令牌 {date} 换过",
    never: "从来没有收到过",
    sometimesOff: "平时会关机",
  },
  page: {
    tag: "不在集群里",
    notFound: "这个集群下面没有叫 {name} 的机器。",
    back: "回到基础设施",
    silent: "{span}没有声音了，最近一次数据在 {at}。可能关机了、断网了，或监控程序停了，从这里分不出来。",
    lastDisk: "磁盘上一次是 {pct}%。",
    /** 有数据时，要看的几样写成一句 */
    attention: { failed: "脚本 {name} 失败了", failedCode: "脚本 {name} 失败了（退出码 {code}）", late: "脚本 {name} 该跑没跑", stopped: "容器 {name} 停了", more: "还有 {n} 样" },
    off: "{span}没有数据，最近一次在 {at}。它平时会关机，所以只记下来，不通知。",
    waiting: "还没有收到过它的数据。在那台机器上跑过安装的命令以后，一分钟内会有；命令里的令牌找不到了，就换一枚。",
    machineTitle: "机器",
    rows: { cpu: "CPU", memory: "内存", os: "系统", kernel: "内核", hardware: "硬件", uptime: "开机多久", last: "最近一次数据", added: "登记", sometimesOff: "平时会关机" },
    hardwareGood: "都正常（查了 {checks} 项）",
    cpuValue: "{cores} 核",
    yes: "会",
    no: "不会",
    silencesTitle: "没有声音的时候",
    silencesAside: "最近 {n} 次",
    silencesEmpty: "没有过。",
    silenceCols: { from: "从", to: "到", span: "一共" },
    ongoing: "还没有回来",
  },
};
