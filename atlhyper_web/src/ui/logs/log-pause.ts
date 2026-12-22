/**
 * 日志页的暂停：展开一行或往前翻时，把列表固定在后端给的这一页的时间窗上，不再刷新。
 * 暂停与停下时的查询条件（含集群）绑在一起：集群、条件或时间范围一变就回到实时。
 * 换了条件、新结果还没回来时，列表里是上一组条件留着的占位结果（keepPreviousData），⛔ 不能拿它固定：
 * 这时只记下「停在这组条件的第一份结果上」（window 为 null）、不再刷新，结果回来之前显示加载中；
 * 之后再展开一行或往前翻时，按这份结果的时间窗固定。
 * 地址里带了一段时间（从别的页跳过来）时列表就看那一段：时间窗本来就是固定的，不刷新、也没有暂停与「回到最新」。
 */
import type { LogQueryResult } from "@/types/model/log";

export type LogWindow = { from: string; to: string };

/** 暂停：停在哪组条件下（scope）；window 是固定的时间窗，停在这组条件的第一份结果上、还没换成固定时间窗时为 null */
export interface LogPin {
  scope: string;
  window: LogWindow | null;
}

/** 一组查询条件的标识：集群 + 条件（含顶栏的时间范围） */
export function pinScope(clusterId: string, filter: unknown): string {
  return JSON.stringify([clusterId, filter]);
}

/** 当前这组条件下生效的暂停；别的集群或条件下停的不算（回到实时） */
export function activePin(pin: LogPin | null, scope: string): LogPin | null {
  return pin?.scope === scope ? pin : null;
}

/** 列表看哪一段：live 实时（只取第一页、定时刷新）；window 是固定的时间窗，null 时按顶栏的范围取。
 *  range 是地址里带的一段时间：有它时就看这一段，不实时 */
export function listSpan(range: LogWindow | null, pin: LogPin | null): { live: boolean; window: LogWindow | null } {
  if (range) return { live: false, window: { from: range.from, to: range.to } };
  return { live: pin === null, window: pin?.window ?? null };
}

/** 条件变了之后还留不留着暂停：离开停下时的那组条件就丢掉（之后回到那组条件是实时，A → B → A 不恢复旧的暂停）。
 *  顶栏换时间范围、换集群不经过筛选的清除，靠它丢 */
export function keptPin(pin: LogPin | null, scope: string): LogPin | null {
  return activePin(pin, scope);
}

/** 实时时点「加载更早的」之后怎么做：pending 是点的时候那组条件。fetch 翻一页（之后清掉）/ wait 还没换到固定时间窗或正在取 /
 *  drop 丢掉（条件已变、没有更早的页、显示的是占位结果），⛔ 不留到别的条件下再翻 */
export type MoreStep = "fetch" | "wait" | "drop";

export function moreAfterPinStep(
  pending: string | null,
  scope: string,
  fixed: boolean,
  list: { hasNextPage?: boolean; isFetching: boolean; isPlaceholderData: boolean },
): MoreStep {
  if (pending === null || pending !== scope) return "drop";
  if (!fixed || list.isFetching) return "wait";
  return list.hasNextPage && !list.isPlaceholderData ? "fetch" : "drop";
}

/** 列表查询现在给的结果：数据，它是不是上一组条件留着的占位，有没有出错 */
export interface ListResult {
  data?: { pages: LogQueryResult[] };
  isPlaceholderData: boolean;
  isError?: boolean;
}

/** 结果是这组条件的（不是占位）时的第一页 */
function currentFirstPage(list: ListResult): LogQueryResult | undefined {
  return list.isPlaceholderData ? undefined : list.data?.pages[0];
}

/** 按时间窗固定：把这一页（这组条件的结果）原样放进固定时间窗的缓存 */
export type PinStep = { kind: "pin"; window: LogWindow; page: LogQueryResult };

/** 点暂停时怎么做：already 已经停了（或看的本来就是地址里带的一段，range） / pin 按这一页的时间窗固定 / wait 停在这组条件的第一份结果上（还没回来）/ none 停不了 */
export type PauseStep = { kind: "already" } | PinStep | { kind: "wait" } | { kind: "none" };

export function pauseStep(active: LogPin | null, list: ListResult, range: LogWindow | null = null): PauseStep {
  if (range || active?.window) return { kind: "already" };
  const first = currentFirstPage(list);
  if (first?.window) return { kind: "pin", window: first.window, page: first };
  if (active) return { kind: "already" };
  // 显示的是上一组条件的占位结果：不拿它固定
  if (list.data && list.isPlaceholderData) return { kind: "wait" };
  return { kind: "none" };
}

/** 列表怎么显示：waiting 停了、这组条件的结果还没回来（不显示占位，显示加载中；出错时照常显示错误）/ pausedAt 停着时这段时间的终点。
 *  实时与否只看有没有暂停（取数要先知道它）：有暂停就不刷新 */
export interface LogListView {
  waiting: boolean;
  pausedAt: string | null;
}

export function logListView(active: LogPin | null, list: ListResult): LogListView {
  if (!active) return { waiting: false, pausedAt: null };
  if (active.window) return { waiting: false, pausedAt: active.window.to };
  const first = currentFirstPage(list);
  return { waiting: first === undefined && !list.isError, pausedAt: first?.window?.to ?? null };
}
