import { useEffect, useState, type RefCallback } from "react";

/**
 * 量容器的实际宽度（像素），图按它画：一个单位就是一个像素，字和线粗不随宽窄变形。
 * 量到之前是 0，图先不画。容器晚一点才出现（先是空状态）也量得到。
 */
export function useMeasuredWidth<T extends HTMLElement = HTMLDivElement>(): [RefCallback<T>, number] {
  const [ref, width] = useMeasuredBox<T>();
  return [ref, width];
}

/** 同上，连高度一起量：图要填满卡片剩下的地方时用 */
export function useMeasuredBox<T extends HTMLElement = HTMLDivElement>(): [RefCallback<T>, number, number] {
  const [el, setEl] = useState<T | null>(null);
  const [box, setBox] = useState({ width: 0, height: 0 });
  useEffect(() => {
    if (!el) return;
    const ro = new ResizeObserver(([e]) => {
      const width = Math.round(e.contentRect.width);
      const height = Math.round(e.contentRect.height);
      setBox((b) => (b.width === width && b.height === height ? b : { width, height }));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return [setEl, box.width, box.height];
}
