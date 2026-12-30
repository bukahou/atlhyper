/** 外面的机器上的应用：机器页上那张卡片。日文在 ui-machine-apps-ja.ts，英文在 ui-machine-apps-en.ts。 */
import type { MachineDetail } from "@/api/machines";

export const machineAppsZh = {
  title: "应用",
  count: "{n} 个服务",
  last: "最近一次请求",
  alsoOn: "也跑在 {machines} 上，数是合起来的",
  off: "这台机器没有选要收应用的链路。应用接了 OpenTelemetry 的，加上以后看得到服务、链路、错误。",
  rerun: "已经选了，在这台机器上再跑一次命令就开始收。",
  switching: "已经选了，一分钟内开始收，不用跑命令。",
  notListening: "口没有开起来，应用送不进来。",
  empty: "还没有收到过。照下面写，应用有了请求，一两分钟后出现在这里。",
  dropped: {
    traces: "最近一小时有 {n} 段链路（{size}）没有存下来：一台机器每分钟最多存 {limit}。请求数会比真的少。",
    metrics: "最近一小时有 {n} 个应用指标（{size}）没有存下来：一台机器每分钟最多存 {limit}。",
    logs: "最近一小时有 {n} 条应用自己送的日志（{size}）没有存下来：一台机器每分钟最多存 {limit}。",
  } satisfies Record<MachineDetail["apps"]["drops"][number]["kind"], string>,
  how: {
    title: "怎么接一个应用",
    any: "用标准的 OpenTelemetry，不用装我们的东西：给应用加上下面几个环境变量。不用填主控的地址，也不用令牌。",
    plain: "直接跑在机器上的",
    dockerRun: "docker run 起的",
    compose: "Compose 起的",
    firewall: "容器里连不上、而且这台机器开着 ufw 防火墙的，放行这一条（{address} 是 Docker 给这台机器的地址，不对外）：",
    noDocker: "没有看到 Docker，容器里的应用还送不了。",
    grpc: "用 gRPC 的，端口写 {port}。",
    limit: "一台机器每分钟最多存约 {n} 段链路，多的丢掉，丢了多少写在这里。断网时先存在这台机器上，最多 150 MB。",
  },
};
