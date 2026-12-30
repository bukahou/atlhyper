/**
 * 最上面选的「看哪个环境」（纯函数部分）：选过的按集群各记各的；没选过的看正式，集群里没有正式时看全部；
 * 只有一组环境时不用选，也不筛。空串 = 全部。
 */
import type { EnvironmentGroup, ServiceDirectoryView } from "@/api/service-directory";

/** 选过的：集群编号 → 哪一组（空串 = 全部），存成一条 JSON */
export type RememberedEnvs = Record<string, string>;

export function parseRemembered(raw: string): RememberedEnvs {
  try {
    const value: unknown = JSON.parse(raw);
    if (typeof value !== "object" || value === null) return {};
    return Object.fromEntries(Object.entries(value).filter((e): e is [string, string] => typeof e[1] === "string"));
  } catch {
    return {};
  }
}

/** 链接里带的环境名属于哪一组；没有写环境的（空串）在几组里都有时说不准，看全部 */
export function groupOfEnv(environments: EnvironmentGroup[], env: string): string {
  const hits = environments.filter((e) => e.names.includes(env));
  return hits.length === 1 ? hits[0].group : (environments.find((e) => e.group === env)?.group ?? "");
}

export function chosenEnv(directory: Pick<ServiceDirectoryView, "environments" | "production">, remembered: string | undefined, linked: string | null): string {
  const { environments, production } = directory;
  if (environments.length <= 1) return "";
  if (linked !== null) return groupOfEnv(environments, linked);
  if (remembered === "") return "";
  const has = (group: string | undefined) => environments.some((e) => e.group === group);
  if (remembered !== undefined && has(remembered)) return remembered;
  return has(production) ? production : "";
}
