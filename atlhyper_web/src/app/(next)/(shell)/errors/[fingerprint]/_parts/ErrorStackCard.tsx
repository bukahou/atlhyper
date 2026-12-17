"use client";

/**
 * 出错的位置：从出错的那一帧往外。自己的代码逐帧列出，连续的库与运行时的帧折成一行（可以展开）。
 * 帧的归属（自己的代码 / 库）由后端按函数全名与源文件路径给。
 */
import { useState } from "react";
import type { ErrorGroupDetail, ErrorStackFrame } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Card, Empty } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";

type Block = { kind: "own"; frame: ErrorStackFrame; index: number } | { kind: "lib"; frames: ErrorStackFrame[]; start: number };

/** 相邻的库帧并成一块（只是排版，不改顺序与内容） */
function blocksOf(frames: ErrorStackFrame[]): Block[] {
  const out: Block[] = [];
  frames.forEach((f, i) => {
    const last = out[out.length - 1];
    if (f.class === "lib") {
      if (last && last.kind === "lib") last.frames.push(f);
      else out.push({ kind: "lib", frames: [f], start: i });
    } else {
      out.push({ kind: "own", frame: f, index: i });
    }
  });
  return out;
}

function at(f: { file: string; line: number }) {
  return f.line > 0 ? `${f.file}:${f.line}` : f.file;
}

export function ErrorStackCard({ d }: { d: ErrorGroupDetail }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.stack;
  const [expanded, setExpanded] = useState(false);
  if (d.locks.content) {
    return (
      <Card title={x.title} aside={<span>{x.aside}</span>}>
        <div className="card-bd">
          <Locked need="traces.read" note={t.ui.errors.detail.locks.content} />
        </div>
      </Card>
    );
  }
  const stack = d.stack;
  if (!stack || stack.frames.length === 0) {
    // 没有调用栈：按操作归类；同一段日志记录上记了源码位置时给出来
    const loc = d.codeLocation;
    return (
      <Card title={x.title} aside={<span>{x.aside}</span>}>
        <Empty>{x.empty}</Empty>
        {loc && <div className="chain-ft mono">{fill(x.codeLocation, { at: at(loc) })}</div>}
      </Card>
    );
  }
  // 出错的那一帧：第一帧自己的代码（库的帧在最前面时，往外找到的第一帧自己的代码才是业务出错的地方）
  const topOwn = stack.frames.findIndex((f) => f.class === "own");
  return (
    <Card title={x.title} aside={<span>{x.aside}</span>}>
      <div className="stack">
        {blocksOf(stack.frames).map((b) =>
          b.kind === "own" ? (
            <div key={b.index} className={`sf${b.index === topOwn ? " top" : ""}`}>
              <code>
                {b.frame.function}
                {b.index === topOwn && <em>{x.top}</em>}
              </code>
              <span>{at(b.frame)}</span>
            </div>
          ) : expanded ? (
            b.frames.map((f, j) => (
              <div key={`${b.start}-${j}`} className="sf lib">
                <code>{f.function}</code>
                <span>{at(f)}</span>
              </div>
            ))
          ) : (
            <button key={b.start} type="button" className="sf lib" onClick={() => setExpanded(true)}>
              <code>{fill(x.lib, { n: b.frames.length })}</code>
              <span>{x.showLib}</span>
            </button>
          ),
        )}
      </div>
      {(expanded || stack.truncated) && (
        <div className="chain-ft">
          {expanded && (
            <button type="button" className="chip" onClick={() => setExpanded(false)}>
              {x.hideLib}
            </button>
          )}
          {stack.truncated && <span>{x.truncated}</span>}
        </div>
      )}
      {stack.source && <div className="chain-ft">{x.source[stack.source] ?? stack.source}</div>}
    </Card>
  );
}
