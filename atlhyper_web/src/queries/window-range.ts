/**
 * 收 from / to 的接口的时间范围：key 进缓存键，resolve 在取数那一刻给出起止（见 ui/hooks/windowRange.ts）。
 */
export interface WindowRange {
  key: string;
  resolve: () => { from?: string; to?: string };
}
