"use client";

/** 长说明：平时只有一行（写不下的省略），点一下看全、再点收回。表里一格放几行说明时用，免得一行撑到十来行高 */
import { useState } from "react";

export function LongText({ children }: { children: string }) {
  const [open, setOpen] = useState(false);
  return (
    <button type="button" className="long-text" aria-expanded={open} onClick={() => setOpen(!open)}>
      <span>{children}</span>
      <i aria-hidden="true">{open ? "▾" : "▸"}</i>
    </button>
  );
}
