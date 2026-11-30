/** 邮箱地址的格式检查（只看形状，不判断能否送达）。发件设置与邮件接收人共用 */
export function emailValidator(email: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email);
}
