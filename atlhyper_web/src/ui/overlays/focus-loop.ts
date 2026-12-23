/** 浮层里按 Tab 的去处（纯函数，便于单测）：到头了从另一头接着走，焦点不在里面时从头（或从尾）开始；不用管时为 null */
export function nextInLoop<T>(stops: T[], active: T | null, back: boolean): T | null {
  if (stops.length === 0) return null;
  const at = active === null ? -1 : stops.indexOf(active);
  if (at === -1) return back ? stops[stops.length - 1] : stops[0];
  if (back && at === 0) return stops[stops.length - 1];
  if (!back && at === stops.length - 1) return stops[0];
  return null;
}
