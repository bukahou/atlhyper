"use client";

import { useEffect } from "react";

/**
 * 打开页面时地址里带了某个参数（如 ?service=checkout），挂载后交给 set 一次（之后由页面自己的状态管）。
 * 在挂载后读 window.location：静态页预渲染时没有地址，挂载前读会让服务端与浏览器渲染出的内容不一致
 */
export function useInitialParam(name: string, set: (value: string) => void) {
  useEffect(() => {
    const v = new URLSearchParams(window.location.search).get(name);
    if (v !== null) set(v);
  }, [name, set]);
}
