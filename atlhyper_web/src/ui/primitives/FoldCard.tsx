"use client";

/** 平时收成一行的一块：标题、一句话的现状，点开看全部。地址的 # 指着它时一进来就开着 */
import { useState, useSyncExternalStore, type ReactNode } from "react";
import { hashTargets } from "@/ui/hooks/useScrollToHash";
import { Card } from "./layout";

const noChange = () => () => {};

/** open：该不该开着由外面定时给（如正在筛）；自己点过之后听自己的 */
export function FoldCard({ id = "", title, summary, open: wanted = false, children }: { id?: string; title: ReactNode; summary?: ReactNode; open?: boolean; children: ReactNode }) {
  const pointed = useSyncExternalStore(noChange, () => hashTargets(window.location.hash, id), () => false);
  const [picked, setPicked] = useState<boolean | null>(null);
  const open = picked ?? (wanted || pointed);
  return (
    <Card id={id || undefined} className="c12">
      <button type="button" className="fold-ln" aria-expanded={open} onClick={() => setPicked(!open)}>
        <b>{title}</b>
        {summary}
        <i aria-hidden="true">{open ? "▾" : "▸"}</i>
      </button>
      {open && children}
    </Card>
  );
}
