/**
 * 通知页的显示用小工具：秒数写成「30 秒 / 5 分钟 / 4 小时」。只做显示。
 */
export function secondsText(seconds: number, u: { seconds: string; minutes: string; hours: string; days: string }): string {
  if (seconds % 86400 === 0 && seconds >= 86400) return u.days.replace("{n}", String(seconds / 86400));
  if (seconds % 3600 === 0 && seconds >= 3600) return u.hours.replace("{n}", String(seconds / 3600));
  if (seconds % 60 === 0 && seconds >= 60) return u.minutes.replace("{n}", String(seconds / 60));
  return u.seconds.replace("{n}", String(seconds));
}
