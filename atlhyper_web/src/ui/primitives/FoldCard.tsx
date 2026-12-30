"use client";

/** 平时收成一行的一块：标题、一句话的现状，点开看全部。地址的 # 指着它时一进来就开着。几块合在一张卡里用 FoldLine，没有可看的用 PlainLine */
import { useState, useSyncExternalStore, type ReactNode } from "react";
import { hashTargets } from "@/ui/hooks/useScrollToHash";
import { Card } from "./layout";

const noChange = () => () => {};

interface FoldProps {
  id?: string;
  title: ReactNode;
  summary?: ReactNode;
  /** 该不该开着由外面定时给（如正在筛）；自己点过之后听自己的 */
  open?: boolean;
  children: ReactNode;
}

function Fold({ id = "", title, summary, open: wanted = false, children }: FoldProps) {
  const pointed = useSyncExternalStore(noChange, () => hashTargets(window.location.hash, id), () => false);
  const [picked, setPicked] = useState<boolean | null>(null);
  const open = picked ?? (wanted || pointed);
  return (
    <>
      <button type="button" className="fold-ln" aria-expanded={open} onClick={() => setPicked(!open)}>
        <b>{title}</b>
        {summary}
        <i aria-hidden="true">{open ? "▾" : "▸"}</i>
      </button>
      {open && children}
    </>
  );
}

export const FoldCard = (props: FoldProps) => (
  <Card id={props.id || undefined} className="c12">
    <Fold {...props} />
  </Card>
);

/** 卡里的一行，点开看全部 */
export const FoldLine = (props: FoldProps) => (
  <div id={props.id || undefined}>
    <Fold {...props} />
  </div>
);

/** 卡里的一行，没有可点开的；action：后面跟着的按钮 */
export function PlainLine({ id, title, action, children }: { id?: string; title: ReactNode; action?: ReactNode; children: ReactNode }) {
  return (
    <div id={id} className="fold-ln plain">
      <b>{title}</b>
      <span>{children}</span>
      {action}
    </div>
  );
}
