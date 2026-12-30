/** 接口清单上的即时筛选：数据已经在手里，只挑要显示的行（先后与条数由后端给）。 */
import type { TraceOperation } from "@/api/observe-apm";

export interface OperationFilter {
  /** 搜的字：接口名或服务名里有它；几个词用空格隔开，都要有 */
  text: string;
  only: "" | "failed" | "slow";
  /** 只看哪个服务；空串 = 全部 */
  service: string;
  /** 与 service 一起：哪个命名空间的；空串 = 不分 */
  namespace: string;
}

export function shownOperations(rows: TraceOperation[], f: OperationFilter): TraceOperation[] {
  const words = f.text.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return rows.filter((o) => {
    if (f.service && (o.service !== f.service || (f.namespace && o.namespace && o.namespace !== f.namespace))) return false;
    if (f.only === "failed" && !(o.errorPct > 0)) return false;
    if (f.only === "slow" && !o.slow) return false;
    const name = `${o.service} ${o.name}`.toLowerCase();
    return words.every((w) => name.includes(w));
  });
}

/** 搜索框里写的是一条链路的编号时给出它（32 位十六进制，W3C Trace Context 的写法），否则为空串 */
export function traceIdIn(text: string): string {
  const id = text.trim().toLowerCase();
  return /^[0-9a-f]{32}$/.test(id) ? id : "";
}

/** 一行的标识：同名的接口在几个服务、几个环境里都有 */
export const operationKey = (o: Pick<TraceOperation, "namespace" | "service" | "environment" | "name">) => JSON.stringify([o.namespace, o.service, o.environment, o.name]);
