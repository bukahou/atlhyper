/** 结论里说「从外面探测」的句子（故障链外部一环的证据与为什么），日文在 ui-insight-external-ja.ts */
export const externalCodesZh = {
  "why.external_reachable": "这段时间从外面探测了 {count} 次都打开了，排除外部：用户从外面访问是通的。",
  "why.external_unverified": "这段时间从外面都有回应，但有 {count} 次回的是 4xx：没人给这个入口填过检查地址，默认打开的首页从来没打开成功过，不知道它好不好。只能排除「连不上」。",
  "why.external_no_data": "这段时间没有这个域名的探测结果，判断不了外部。",
  "why.external_first": "外部探测先发现：比集群里最早出问题的一环（源头）早 {leadSeconds} 看到打不开。它是从外面看到的症状，不是链上的一环；集群里最早出问题的仍是源头。",
  "evidence.probe_attempts": "最近几次从外面探测",
  "evidence.probe_window": "事件这段时间探测了 {count} 次，{failed} 次没打开",
  "evidence.probe_window_unverified": "事件这段时间探测了 {count} 次，{failed} 次没打开；{unverified} 次有回应但不知道好不好",
  "evidence.probe_unverified": "有回应，但 {path} 回 {status}，不知道好不好（没人填过检查地址）",
  "evidence.probe_ok": "打开了（状态码 {status}）",
  "evidence.probe_bad_status": "收到了回应，但状态码 {status} 不算打得开",
  "evidence.probe_error": "没打开：{errorType}",
  "evidence.probe_dns": "域名解析",
  "evidence.cert_plain_http": "没有证书（这个入口只开了 http）",
  "evidence.probe_phases": "最近一次花在哪",
};
