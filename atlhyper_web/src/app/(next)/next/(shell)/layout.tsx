import { Shell } from "@/ui/shell/Shell";

/** 带外壳（侧栏 + 顶栏）的页面；登录页不在这一组里 */
export default function ShellLayout({ children }: { children: React.ReactNode }) {
  return <Shell>{children}</Shell>;
}
