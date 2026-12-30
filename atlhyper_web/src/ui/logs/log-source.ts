/**
 * 一条日志是谁打的。应用自己发来的带服务名；从容器的标准输出收来的没有，只知道是哪个 Pod 的哪个容器。
 */
import { isOutside } from "@/ui/services/outside";

type Origin = { serviceName: string; resource?: Record<string, string> };

const ORIGIN_KEYS = { namespace: "k8s.namespace.name", pod: "k8s.pod.name", container: "k8s.container.name" } as const;
export type OriginField = keyof typeof ORIGIN_KEYS;

/** 列表里那一格：服务名，没有就写 Pod 名 */
export const logSource = (e: Origin): string => e.serviceName || e.resource?.[ORIGIN_KEYS.pod] || "";

/** 展开后列的：命名空间、Pod、容器，有哪项列哪项；跑在外面的机器上的列是哪台（集群里的也写 host.name，那是节点或 Pod，不列） */
export const logOrigin = (e: Origin): [OriginField | "machine", string][] => {
  const machine = isOutside(e.resource?.["service.namespace"] ?? "") ? e.resource?.["host.name"] : undefined;
  if (machine) return [["machine", machine]];
  return (Object.keys(ORIGIN_KEYS) as OriginField[]).flatMap((field) => {
    const value = e.resource?.[ORIGIN_KEYS[field]];
    return value ? [[field, value] as [OriginField, string]] : [];
  });
};

/** 服务所在的命名空间与环境，用来认出是哪个服务；没写时不知道 */
export const logNamespace = (e: Origin): string | undefined => e.resource?.["service.namespace"] || e.resource?.[ORIGIN_KEYS.namespace];
export const logEnvironment = (e: Origin): string | undefined => e.resource?.["deployment.environment.name"] || e.resource?.["deployment.environment"];
