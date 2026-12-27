/**
 * 主控换了一版、开着的网页还是原来那一版时怎么办：自动刷新一次；页面上有没保存的内容、或已经为这一版刷新过的，只提示、由人来点。
 */
export type NewVersionStep = "none" | "reload" | "notice";

export function newVersionStep(x: { own: string; served: string | null; reloadedFor: string | null; unsaved: boolean }): NewVersionStep {
  if (x.served === null || x.served === x.own) return "none";
  return x.unsaved || x.reloadedFor === x.served ? "notice" : "reload";
}

const RELOADED_FOR = "atlhyper-reloaded-for";
const RELOAD_TOLD = "atlhyper-reload-told";

/** 这个标签页为哪一版自动刷新过；存不了时当作已经刷新过（宁可不自动刷新，不能来回刷） */
export function reloadedFor(served: string): string | null {
  try {
    return sessionStorage.getItem(RELOADED_FOR);
  } catch {
    return served;
  }
}

/** 记下要为这一版自动刷新；没记成时返回 false（不刷新） */
export function rememberReload(served: string): boolean {
  try {
    sessionStorage.setItem(RELOADED_FOR, served);
    sessionStorage.removeItem(RELOAD_TOLD);
    return sessionStorage.getItem(RELOADED_FOR) === served;
  } catch {
    return false;
  }
}

/** 刚刚自动刷新过、还没告诉过人：只有第一次问时为真 */
export function takeReloadNotice(): boolean {
  try {
    if (sessionStorage.getItem(RELOADED_FOR) === null || sessionStorage.getItem(RELOAD_TOLD) !== null) return false;
    sessionStorage.setItem(RELOAD_TOLD, "1");
    return true;
  } catch {
    return false;
  }
}
