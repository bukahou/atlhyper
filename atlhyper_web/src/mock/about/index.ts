/**
 * 关于页的演示数据（没有 audit.read 时整页展示，均为虚构）
 */
import type { AboutResponse } from "@/api/about";

const ago = (seconds: number) => new Date(Date.now() - seconds * 1000).toISOString();

export const MOCK_ABOUT: AboutResponse = {
  master: { version: "v1.5.0-0000000", commit: "0000000", startedAt: ago(12 * 86400) },
  schemaVersion: 8,
  agents: [
    { clusterId: "demo-east", version: "v1.5.0-0000000", status: "online", lastSeen: ago(12) },
    { clusterId: "demo-west", version: "v1.4.2-0000000", status: "offline", lastSeen: ago(3 * 86400) },
  ],
  components: [
    { key: "master", state: "ok", detail: { code: "about.master_running", params: { uptimeSeconds: 12 * 86400 } } },
    { key: "agent:demo-east", state: "ok", detail: { code: "about.agent_online", params: { lastSeenSeconds: 12 } } },
    { key: "agent:demo-west", state: "down", detail: { code: "about.agent_offline", params: { lastSeenSeconds: 3 * 86400 } } },
    { key: "telemetry:demo-east", state: "ok", detail: { code: "about.telemetry_ok", params: {} } },
    { key: "llm", state: "ok", detail: { code: "about.llm_ok", params: { provider: "Demo model" } } },
  ],
};

/** 演示时「页面」一行也用虚构版本：真实的页面版本不和演示数据出现在同一视图 */
export const MOCK_WEB_VERSION = "v1.5.0-0000000";
