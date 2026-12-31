// 通用格式化工具

/** 字节 → 给人看的写法：按 1024 进位，单位写 KiB / MiB / GiB（与 K8s 的 Mi / Gi 同一个东西；后端的 convert.BytesText 同一套写法） */
export function formatBytes(bytes: number, decimals = 2): string {
  if (bytes === 0) return "0 B";
  const k = 1024;
  const dm = decimals < 0 ? 0 : decimals;
  const sizes = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  const i = Math.min(Math.max(Math.floor(Math.log(Math.abs(bytes)) / Math.log(k)), 0), sizes.length - 1);
  return parseFloat((bytes / Math.pow(k, i)).toFixed(dm)) + " " + sizes[i];
}
