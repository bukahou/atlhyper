/**
 * 同名的服务（列表的行、依赖图的方块）靠什么分开：标不标、标哪一样由后端给（distinguishBy），这里只按码取值与说法。
 */
import { fill } from "@/lib/format/template";
import { namespaceText } from "./outside";

export interface DistinguishInput {
  distinguishBy: "" | "environment" | "namespace" | "both";
  namespace: string;
  environment: string;
}

interface DistinguishTexts {
  env: { unlabeled: string; both: string };
  outside: { namespace: string; namespaceOf: string };
}

/** 方块或行上加的那一小段；名字唯一（后端给空串）时为空串 */
export function distinguishText(n: DistinguishInput, s: DistinguishTexts): string {
  const env = n.environment || s.env.unlabeled;
  switch (n.distinguishBy) {
    case "environment":
      return env;
    case "namespace":
      return namespaceText(n.namespace, s);
    case "both":
      return fill(s.env.both, { namespace: namespaceText(n.namespace, s), env });
    default:
      return "";
  }
}
