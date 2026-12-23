/**
 * 关于页「各部分现在的状态」：后端给代码与参数，这里把参数换成模板要的文字（信号用中日文名，不出现内部键）。
 */
export interface AboutDetailFormat {
  uptime: (seconds: number) => string;
  since: (seconds: number) => string;
  /** 几个信号名之间的标点 */
  listSep: string;
}

export function aboutDetailParams(params: Record<string, unknown>, signalNames: Record<string, string>, fmt: AboutDetailFormat) {
  return {
    uptime: typeof params.uptimeSeconds === "number" ? fmt.uptime(params.uptimeSeconds) : "",
    ago: typeof params.lastSeenSeconds === "number" ? fmt.since(params.lastSeenSeconds) : "",
    signals: Array.isArray(params.signals) ? params.signals.map((s) => signalNames[String(s)] ?? String(s)).join(fmt.listSep) : "",
    provider: typeof params.provider === "string" ? params.provider : "",
  };
}
