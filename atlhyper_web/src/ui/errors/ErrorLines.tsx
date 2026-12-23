"use client";

/**
 * 出错那几行：线上那个提交下的代码，出错的那一行标出来，报错信息直接写在它下面（与那一行的缩进对齐）。
 * 要 code.read；凭据类文件后端不给内容，疑似凭据的值后端已替换。
 */
import { Fragment } from "react";
import { useQuery } from "@tanstack/react-query";
import type { CodeTarget } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { codeSnippetQuery } from "@/queries/code";
import { messageIndent } from "./detail";
import { LoadFailed } from "@/ui/states/LoadFailed";

/** 出错的那一行前后各几行 */
const AROUND = 5;

export function ErrorLines({ clusterId, target, path, line, exact, message }: { clusterId: string; target: CodeTarget; path: string; line: number; /** 就是出错的那一行（日志、链路记的位置不一定是）：标红，否则只标出来 */ exact: boolean; message: string }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.snippet;
  const q = useQuery(codeSnippetQuery(clusterId, target, path, line, AROUND));
  const s = q.data;
  if (!s || s.withheld) {
    return (
      <>
        <p className="ed-note">{q.isPending ? x.loading : s?.withheld ? x.withheld : <LoadFailed query={q} line what={x.failed} />}</p>
        {message && <p className="ed-msg">{message}</p>}
      </>
    );
  }
  return (
    <>
      {/* 代码块自己横向滚动：能用键盘滚，所以进得了焦点 */}
      <div className="ed-code" role="region" aria-label={path} tabIndex={0}>
        {s.lines.map((text, i) => {
          const n = s.startLine + i;
          if (n !== s.highlight) {
            return (
              <div key={n}>
                <i>{n}</i>
                <span>{text}</span>
              </div>
            );
          }
          return (
            <Fragment key={n}>
              <div className={exact ? "bad" : "near"}>
                <i>{n}</i>
                <span>{text}</span>
              </div>
              {message && (
                <div className="msg">
                  <i />
                  <span>{messageIndent(text) + message}</span>
                </div>
              )}
            </Fragment>
          );
        })}
      </div>
      {s.redacted && <p className="ed-note">{x.redacted}</p>}
    </>
  );
}
