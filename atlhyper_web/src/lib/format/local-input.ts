/**
 * datetime-local 输入框的值（看的人的本地时间，YYYY-MM-DDTHH:mm）与时刻互换。
 */
function twoDigits(part: number): string {
  return String(part).padStart(2, "0");
}

/** 把一个时刻写成 datetime-local 输入框认的形式（本地时间，精确到分钟） */
export function toLocalInputValue(moment: Date): string {
  const day = `${moment.getFullYear()}-${twoDigits(moment.getMonth() + 1)}-${twoDigits(moment.getDate())}`;
  return `${day}T${twoDigits(moment.getHours())}:${twoDigits(moment.getMinutes())}`;
}

/** 读 datetime-local 输入框的值（按本地时间）；空或读不出来返回 null */
export function parseLocalInputValue(localValue: string): Date | null {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$/.test(localValue)) return null;
  const parsed = new Date(localValue);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}
