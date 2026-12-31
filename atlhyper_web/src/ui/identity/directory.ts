/**
 * 按（名字、命名空间、环境）查一个服务的身份。身份是后端给的，这里只管查：
 * 各处手里的线索不一样多（日志没有命名空间、K8s 对象没有环境），少几样也要认得出；几个对得上而说法不一时不猜。
 */
import type { ServiceDirectoryView, ServiceIdentity } from "@/api/service-directory";

export interface ServiceRef {
  name: string;
  namespace?: string;
  /** 不给 = 不知道；空串 = 知道它没有写环境 */
  environment?: string;
}

/** 页面上写一个服务要用的几样；known 为假 = 清单里没有它，写完整的名字、用灰的图标 */
export type ShownIdentity = Pick<ServiceIdentity, "name" | "environment" | "app" | "short" | "shared" | "initial" | "color" | "envGroup" | "unlabeled"> & { known: boolean };

export type IdentityLookup = (ref: ServiceRef) => ShownIdentity;

export function unknownIdentity(ref: ServiceRef): ShownIdentity {
  const first = [...ref.name].find((c) => /[\p{L}\p{N}]/u.test(c));
  return { name: ref.name, environment: ref.environment ?? "", app: "", short: ref.name, shared: false, initial: first?.toUpperCase() ?? "?", color: 0, envGroup: "", unlabeled: false, known: false };
}

const sameLook = (a: ServiceIdentity, b: ServiceIdentity) => a.app === b.app && a.short === b.short && a.color === b.color;

export function identityLookup(directory: ServiceDirectoryView | undefined): IdentityLookup {
  const byName = new Map<string, ServiceIdentity[]>();
  /** 一个环境名属于哪一组（后端认好的） */
  const groupOf = (environment: string | undefined) => (environment ? directory?.environments.find((g) => g.names.includes(environment))?.group : undefined);
  for (const s of directory?.services ?? []) byName.set(s.name, [...(byName.get(s.name) ?? []), s]);
  return (ref) => {
    let found = byName.get(ref.name) ?? [];
    const group = groupOf(ref.environment);
    // 只有日志的服务在清单里没有环境名、只有是哪一组：环境名对不上时按组认
    for (const narrower of [found.filter((s) => s.namespace === ref.namespace), found.filter((s) => s.environment === ref.environment), found.filter((s) => group !== undefined && s.envGroup === group)]) {
      const both = narrower.filter((s) => found.includes(s));
      if (both.length > 0) found = both;
    }
    const [one, ...rest] = found;
    if (!one || !rest.every((s) => sameLook(one, s))) return unknownIdentity(ref);
    const sure = rest.every((s) => s.environment === one.environment);
    // 清单里没有写环境、问的人知道（日志自己带着）时用知道的
    return { ...one, known: true, ...(sure ? { environment: one.environment || (one.envGroup === group && ref.environment) || "" } : { environment: "", envGroup: "", unlabeled: false }) };
  };
}
