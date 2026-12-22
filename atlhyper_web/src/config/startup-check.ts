import { backendUrl } from "./backend";

/** 配置不对时写明原因并退出。自己退出：启动时抛错的话，Next 只打印一段日志，进程留着不退也不服务 */
export function exitIfMisconfigured(): void {
  try {
    backendUrl();
  } catch (error) {
    console.error(`启动失败：${(error as Error).message}`);
    process.exit(1);
  }
}
