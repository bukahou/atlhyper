/**
 * 现在提供网页的是哪一版（= 主控的版本，地址不在 /api/ 下，谁都能问）。
 */
const TIMEOUT_MS = 5_000;

/** 现在提供网页的是哪一版；问不到（正在换版、断网）时为 null */
export async function fetchWebVersion(): Promise<string | null> {
  try {
    const res = await fetch("/web-version", { cache: "no-store", credentials: "omit", signal: AbortSignal.timeout(TIMEOUT_MS) });
    const body = (await res.json()) as { version?: unknown };
    return res.ok && typeof body.version === "string" && body.version !== "" ? body.version : null;
  } catch {
    return null;
  }
}
