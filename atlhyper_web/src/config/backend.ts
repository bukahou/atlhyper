/**
 * 后端（主控的网页接口）的地址，只在服务端用。读运行时的环境变量 API_URL：换后端地址不用重新构建镜像。
 * 正式构建没设或写错就启动失败（src/instrumentation.ts 启动时先读一次），不悄悄连一个猜的地址；开发时没设用本机默认值。
 */
const DEV_BACKEND = "http://localhost:8080";

export function backendUrl(value = process.env.API_URL, production = process.env.NODE_ENV === "production"): string {
  const address = value?.trim();
  if (!address) {
    if (production) throw new Error("没有设置 API_URL：填主控网页接口的地址，如 http://atlhyper-controller:8080");
    return DEV_BACKEND;
  }
  if (!URL.canParse(address) || !/^https?:$/.test(new URL(address).protocol)) throw new Error(`API_URL 不是 http(s) 地址：${address}`);
  return address;
}
