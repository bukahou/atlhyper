/**
 * 环境变量配置
 * 集中管理所有环境变量，提供类型安全
 */

const isDev = process.env.NODE_ENV === "development";

export const env = {
  // API 配置
  // 统一使用相对路径，由 src/app/api/ 下的路由转给后端；后端地址见 src/config/backend.ts
  apiUrl: "",

  // 数据刷新间隔（毫秒），默认 30 秒
  refreshInterval: Number(process.env.NEXT_PUBLIC_REFRESH_INTERVAL) || 30000,

  // 页面的版本：镜像构建时由 VERSION 注入（与镜像标签一致）；本地开发为 local
  appVersion: process.env.NEXT_PUBLIC_APP_VERSION || "local",

  // 运行环境
  isDev,
  isProd: process.env.NODE_ENV === "production",
} as const;

// 导出类型
export type Env = typeof env;
