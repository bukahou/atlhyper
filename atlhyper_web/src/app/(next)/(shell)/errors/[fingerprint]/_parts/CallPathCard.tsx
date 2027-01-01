"use client";

/**
 * 从哪调过来的：最上面是出错的那一层，先列出错的那条线（后端按位置分主次），其余收成一句；点开列出每一层。
 * 先画错误详情里的调用栈（立即有）；代码位置到了以后改用它的（归属按在不在这个服务的仓库里、带仓库路径与链接）。
 */
import { useState } from "react";
import type { ErrorCodeView } from "@/api/code";
import type { ErrorGroupDetail, ErrorStackFrame } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { callPathView, locationOf, shortFunction } from "@/ui/errors/detail";
import { fill } from "@/lib/format/template";
import { Card } from "@/ui/primitives/layout";

type Frame = Omit<ErrorStackFrame, "class"> & { class: ErrorCodeView["frames"][number]["class"]; repoPath?: string; url?: string };

function Place({ f }: { f: Frame }) {
  const { file } = locationOf(f.repoPath || f.file, f.line);
  const full = f.repoPath || f.file;
  return f.url ? <a href={f.url} target="_blank" rel="noreferrer" title={full}>{file}</a> : <span title={full}>{file}</span>;
}

export function CallPathCard({ stack, view, wide }: { stack: NonNullable<ErrorGroupDetail["stack"]>; view: ErrorCodeView | undefined; /** 独占一行（出错的请求不在它右边） */ wide: boolean }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.path;
  const [open, setOpen] = useState(false);
  const coded = view && view.frames.length === stack.frames.length ? view : undefined;
  const frames: Frame[] = coded ? coded.frames : stack.frames;
  const p = callPathView(coded ? coded.callPath : stack.callPath, frames, stack.truncated, x);
  const at = p.rows[0]?.frame ?? -1;
  const row = (f: Frame, i: number, no: number) => (
    <li key={i} className={`ed-fr${i === at ? " at" : f.class === "own" ? "" : " lib"}`}>
      <i>{no}</i>
      <b title={f.function}>
        {shortFunction(f.function, f.file)}
        {f.class === "generated" && <em>{x.generated}</em>}
      </b>
      <Place f={f} />
    </li>
  );
  return (
    <Card title={x.title} aside={<span>{x.aside}</span>} className={wide ? "c12" : "ed-path"}>
      <ol>
        {open
          ? frames.map((f, i) => row(f, i, i + 1))
          : p.rows.map((r) => [
              r.gap && <li key={`gap-${r.frame}`} className="ed-gap">{r.gap}</li>,
              row(frames[r.frame], r.frame, r.no),
            ])}
      </ol>
      {!open && p.inner && <p className="ed-gap">{p.inner}</p>}
      {open && stack.truncated && <p className="ed-gap">{fill(x.truncated, { n: frames.length })}</p>}
      {(p.rest || p.inner || open) && (
        <button type="button" className="ed-rest" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? x.hide : p.rest || fill(x.all, { n: frames.length })}
        </button>
      )}
    </Card>
  );
}
