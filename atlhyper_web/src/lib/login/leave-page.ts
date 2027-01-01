/**
 * 把浏览器送去外部程序给的地址。只去 http 与 https 的：地址会在本站的页面里执行跳转，javascript: 一类的会变成在本站跑脚本
 * （后端只交出这两种，这里是最后一道）。返回去没去成。
 */
export function leaveTo(address: string): boolean {
  let target: URL;
  try {
    target = new URL(address);
  } catch {
    return false;
  }
  if (target.protocol !== "https:" && target.protocol !== "http:") return false;
  window.location.href = target.href;
  return true;
}
