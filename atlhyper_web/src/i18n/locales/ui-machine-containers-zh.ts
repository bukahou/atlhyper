/** 外面的机器上的 Docker 容器：详情页那张表、列表里的一栏。日文在 ui-machine-containers-ja.ts，英文在 ui-machine-containers-en.ts。 */
import type { Machine, MachineContainer } from "@/api/machines";

export const machineContainersZh = {
  title: "容器",
  running: "{n} 个在跑",
  stopped: "{n} 个停了",
  cols: { container: "容器", image: "镜像", cpu: "CPU", memory: "内存", restarts: "重启", state: "状态", more: "" },
  state: { running: "在跑 · {time}", stopped: "{time}前停了", unknown: "现在说不出" } satisfies Record<MachineContainer["state"], string>,
  /** 停了却不提醒的原因；要提醒的为空 */
  why: {
    "": "",
    one_off: "compose run 起的一次性的，停了不提醒",
    unnamed: "没有起名字的，停了不提醒",
    short: "没开多久就停了，不当成出了事",
    comes_and_goes: "平时就来来去去，停了不提醒",
    together: "同一组的一起停的，不当成出了事",
    reboot: "机器重启之后没有起来，不提醒",
  } satisfies Record<MachineContainer["whyQuiet"], string>,
  /** 列表里的一栏：没有容器可说时 */
  short: { ok: "没有在跑的", off: "没有收", missing: "没有 Docker", denied: "读不了", waiting: "—", gone: "看不到 Docker" } satisfies Record<Machine["docker"], string>,
  /** 详情页那张表上面的一句 */
  line: {
    ok: "",
    off: "这台机器没有选要看 Docker。",
    missing: "装的时候 Docker 没有在跑，或没有装。起来以后再跑一次命令。",
    denied: "用不了这台机器上 Docker 的套接字，看不了容器。",
    waiting: "还没有收到容器的数据，装好以后一两分钟就有。",
    gone: "好几分钟没有收到 Docker 的数据了，多半是 Docker 停了。下面是最后一次看到的。",
  } satisfies Record<Machine["docker"], string>,
  empty: "Docker 在跑，现在一个容器都没有。",
  hint: "停了的只说平时一直开着的：停下 5 分钟没有起来、也没有删掉。是自己退出的还是有人停的，从这里分不出来。",
  openLogs: "看它的日志",
  quiet: "不提醒",
  menu: "管理容器 {name}",
  turnQuiet: "不再提醒这个容器",
  turnLoud: "重新提醒这个容器",
  nowQuiet: "记下了：{name} 停了只在这里写，不通知",
  nowLoud: "记下了：{name} 停了会通知",
};
