"use client";

/**
 * 进页面时地址带着 #id、而那一块要等数据到了才画出来时，等它画好再滚过去（浏览器与客户端路由只在跳转那一刻找一次锚点，
 * 那时这一块还不在页面上，页面就停在顶部）。每次挂载只滚一次，之后用户自己滚不受影响。
 */
import { useEffect, useRef } from "react";

/** 地址的 hash 是不是指向这一块（# 后面逐字相同；会经过 URL 编码的 id 不在此列） */
export function hashTargets(hash: string, id: string): boolean {
  return id !== "" && hash === `#${id}`;
}

export function useScrollToHash(id: string, ready: boolean) {
  const done = useRef(false);
  useEffect(() => {
    if (!ready || done.current || typeof window === "undefined") return;
    if (!hashTargets(window.location.hash, id)) return;
    done.current = true;
    // 等这一帧把这一块画出来再滚
    const frame = requestAnimationFrame(() => document.getElementById(id)?.scrollIntoView({ block: "start" }));
    return () => cancelAnimationFrame(frame);
  }, [id, ready]);
}
