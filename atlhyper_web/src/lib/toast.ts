/**
 * 全局提示条的调用入口：渲染、堆叠、自动消失与读屏播报（aria-live）交给 sonner。
 * 提示条的容器（Toaster）由各根布局自己挂；调用方只用这里的 toast.success / toast.error。
 */
import { toast as sonnerToast } from "sonner";

export const toast = {
  success: (message: string) => {
    sonnerToast.success(message);
  },
  error: (message: string) => {
    sonnerToast.error(message);
  },
};
