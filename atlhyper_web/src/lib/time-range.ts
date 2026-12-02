/**
 * 查询用的时间范围（会进查询键）。
 *
 * 相对范围只有 since，起止时间由后端在收到请求那一刻换算；绝对范围是用户选定的固定起止时间。
 */
export interface TimeRangeParams {
  /** Go duration 字符串，如 "1h" */
  since?: string;
  /** ISO 8601 */
  startTime?: string;
  /** ISO 8601 */
  endTime?: string;
}
