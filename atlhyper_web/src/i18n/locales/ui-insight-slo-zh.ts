// SLO 页与入口的结论（代码见主控 insight 的 codes.go、codes_slo.go）
export const sloCodesZh = {
  "slo.none": "还没有对外网址的 SLO 数据。",
  "slo.ok": "{total} 个网址都达标（按 {span}算）。",
  "slo.too_early": "{count} 个网址的数据还太少（才 {dataSeconds}），先不下结论。",
  "slo.partial_data": "目前只有 {dataSeconds}的数据，还不满 {span}，按已有的算。",
  "slo.no_traffic": "{total} 个网址都没有请求（按 {span}算），还说不上达没达标。",
  "slo.quiet_domains": "另有 {count} 个没有请求。",
  "slo.not_collected": "这一次没读到 {count} 个网址的数据，判断不了它们达没达标。",
  "slo.breaching": "{total} 个网址里有 {count} 个没达标（按 {span}算），最差的是 {host}。",
  "slo.outside_down": "{host} 从外面打不开（打不开的一共 {count} 个）。",
  "slo.exhaust": "照现在的速度，{host} 还能错的 {exhaustSeconds}后用完。",
  "slo.cert_expiring": "{host} 的证书 {daysLeft} 天后到期，还没有续期的迹象（快到期的一共 {count} 个）。",
};
