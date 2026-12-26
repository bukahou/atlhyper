/**
 * 一条日志是谁打的。应用自己发来的带服务名；从容器的标准输出收来的没有，只知道是哪个 Pod 的哪个容器。
 */
type Origin = { serviceName: string; resource?: Record<string, string> };

const ORIGIN_KEYS = { namespace: "k8s.namespace.name", pod: "k8s.pod.name", container: "k8s.container.name" } as const;
export type OriginField = keyof typeof ORIGIN_KEYS;

/** 列表里那一格：服务名，没有就写 Pod 名 */
export const logSource = (e: Origin): string => e.serviceName || e.resource?.[ORIGIN_KEYS.pod] || "";

/** 展开后列的：命名空间、Pod、容器，有哪项列哪项 */
export const logOrigin = (e: Origin): [OriginField, string][] =>
  (Object.keys(ORIGIN_KEYS) as OriginField[]).flatMap((field) => {
    const value = e.resource?.[ORIGIN_KEYS[field]];
    return value ? [[field, value] as [OriginField, string]] : [];
  });
