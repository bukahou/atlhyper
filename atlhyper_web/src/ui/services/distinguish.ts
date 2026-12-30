/**
 * 同名的服务（列表的行、依赖图的方块）靠什么分开：标不标、标哪一样由后端给（distinguishBy），这里只按码取值与说法。
 */
import { fill } from "@/ui/format/template";
import { namespaceText } from "./outside";

export interface DistinguishInput {
  distinguishBy: "" | "environment" | "namespace" | "both";
  namespace: string;
  environment: string;
}

/** 依赖图上一个方块的名字：库名是程序随机起的数据库写成「h2（随机库名 0a1b2c3d）」，其余原样 */
export const mapNodeName = (n: { name: string; randomDatabase?: { system: string; short: string } }, template: string): string => (n.randomDatabase ? fill(template, n.randomDatabase) : n.name);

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
