"use client";

/**
 * 出错的位置：从出错的那一帧往外。自己的代码逐帧列出，连续的库与运行时的帧折成一行（可以展开）。
 * 先画错误详情里的堆栈（立即有）；代码位置（code.read）到了以后，帧的归属改按「在不在这个服务的仓库里」、
 * 自己的代码带仓库路径与链接；在仓库里但文件是生成的（后端按文件头认）也列出来、标明，不当成出错的那一帧。下面接「靠什么定位的」与主位置的片段（StackCodeLayer）。
 */
import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { CodeTarget, ErrorCodeView } from "@/api/code";
import type { ErrorGroupDetail, ErrorStackFrame } from "@/api/errors";
import { StackCodeLayer } from "./StackCodeLayer";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Card, Empty } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";

/** 一帧：错误详情的帧，代码位置到了以后多仓库路径与链接、多一种归属（生成的代码） */
type Frame = Omit<ErrorStackFrame, "class"> & { class: ErrorCodeView["frames"][number]["class"]; repoPath?: string; url?: string };

type Block = { kind: "own"; frame: Frame; index: number } | { kind: "lib"; frames: Frame[]; start: number };

/** 相邻的库帧并成一块（只是排版，不改顺序与内容） */
function blocksOf(frames: Frame[]): Block[] {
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

/** 自己的代码：对到仓库时写仓库路径并链到线上那个提交的那一行 */
function where(f: Frame) {
  if (!f.repoPath || !f.url) return <span>{at(f)}</span>;
  return (
    <a href={f.url} target="_blank" rel="noreferrer" title={at(f)}>
      <span className="repo-path">{at({ file: f.repoPath, line: f.line })}</span>
    </a>
  );
}

type CodeLayer = { query: UseQueryResult<ErrorCodeView>; canRead: boolean; clusterId: string; target: CodeTarget };

export function ErrorStackCard({ d, code }: { d: ErrorGroupDetail; code: CodeLayer }) {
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
    // 没有调用栈：按操作归类；同一段日志记录上记了源码位置时给出来；第二层说靠什么定位的
    const loc = d.codeLocation;
    return (
      <Card title={x.title} aside={<span>{x.aside}</span>}>
        <Empty>{x.empty}</Empty>
        {loc && <div className="chain-ft mono">{fill(x.codeLocation, { at: at(loc) })}</div>}
        <StackCodeLayer {...code} />
      </Card>
    );
  }
  // 代码位置到了以后用它的帧（同一条样例、同样的顺序）；归属改按在不在仓库里
  const coded = code.query.data?.frames;
  const frames: Frame[] = coded && coded.length === stack.frames.length ? coded : stack.frames;
  // 出错的那一帧：第一帧自己的代码（库的帧在最前面时，往外找到的第一帧自己的代码才是业务出错的地方）
  const topOwn = frames.findIndex((f) => f.class === "own");
  return (
    <Card title={x.title} aside={<span>{x.aside}</span>}>
      <div className="stack">
        {blocksOf(frames).map((b) =>
          b.kind === "own" ? (
            <div key={b.index} className={`sf${b.index === topOwn ? " sf-top" : ""}`}>
              <code>
                {b.frame.function}
                {b.index === topOwn && <em>{x.top}</em>}
                {b.frame.class === "generated" && <i>{x.generated}</i>}
              </code>
              {where(b.frame)}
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
      <StackCodeLayer {...code} />
    </Card>
  );
}
