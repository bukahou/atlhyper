import { useEffect, useState, type RefCallback } from "react";

/**
 * 量容器的实际宽度（像素），图按它画：一个单位就是一个像素，字和线粗不随宽窄变形。
 * 量到之前是 0，图先不画。容器晚一点才出现（先是空状态）也量得到。
 */
export function useMeasuredWidth<T extends HTMLElement = HTMLDivElement>(): [RefCallback<T>, number] {
  const [el, setEl] = useState<T | null>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setWidth(Math.round(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return [setEl, width];
}
