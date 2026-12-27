/**
 * 环境变量配置
 * 集中管理所有环境变量，提供类型安全
 */

export const env = {
  // API 配置
  // 接口与网页是同一个主控给的，用相对路径；next dev 时由它转给本机的主控（next.config.ts）
  apiUrl: "",

  // 数据刷新间隔（毫秒），默认 30 秒
  refreshInterval: Number(process.env.NEXT_PUBLIC_REFRESH_INTERVAL) || 30000,

  // 页面的版本：镜像构建时由 VERSION 注入（与镜像标签、主控自报的版本一致）；本地开发为 local
  appVersion: process.env.NEXT_PUBLIC_APP_VERSION || "local",
} as const;
