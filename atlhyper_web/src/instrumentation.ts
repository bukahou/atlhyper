/** 服务启动时跑一次：必填的配置缺了就不启动 */
export async function register() {
  if (process.env.NEXT_RUNTIME === "nodejs") (await import("@/config/startup-check")).exitIfMisconfigured();
}
