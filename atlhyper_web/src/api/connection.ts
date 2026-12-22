/**
 * 全站唯一的连接状态：每个请求的结果报给它，断了就隔几秒探一次，直到有回应。
 *
 * 探测用不带身份的 GET /api/v2/auth/me（谁都能取、不查时序库），不走 axios 实例：
 * 那里发请求前要先换访问令牌，断线时会先卡在换令牌上。
 */
import { env } from "@/config/env";
import { answeredByServer, createConnectionMonitor } from "@/lib/connection";
import { useConnectionStore } from "@/store/connectionStore";

const PROBE_INTERVAL_MS = 3_000;
const PROBE_TIMEOUT_MS = 5_000;

async function probeServer(): Promise<boolean> {
  const res = await fetch(`${env.apiUrl}/api/v2/auth/me`, { cache: "no-store", credentials: "omit", signal: AbortSignal.timeout(PROBE_TIMEOUT_MS) });
  return answeredByServer(res.status, await res.json().catch(() => null));
}

export const connection = createConnectionMonitor({
  probe: probeServer,
  now: () => Date.now(),
  schedule: (run) => void setTimeout(run, PROBE_INTERVAL_MS),
  onChange: (state) => useConnectionStore.setState(state),
});
