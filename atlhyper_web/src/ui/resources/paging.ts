/**
 * 资源清单一次显示多少行（界面上的分页，数据已全部加载；按名字筛、只看不正常的仍对全部数据）。
 */
export const KIND_PAGE = 100;

/** 显示前 limit 行；next 是「再显示」能多出几行（没有更多为 0） */
export function pageOf<T>(rows: T[], limit: number): { rows: T[]; next: number } {
  return { rows: rows.slice(0, limit), next: Math.max(0, Math.min(KIND_PAGE, rows.length - limit)) };
}
