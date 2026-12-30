"use client";

/** 怎么用 Claude 连上来：在程序里填的地址、网页版的几步、Claude Code 的一条命令。没打开 MCP 入口的安装照实说 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { ownProgramsQuery } from "@/queries/programs";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card, CardBody, Note } from "@/ui/primitives/layout";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { LoadingLines } from "@/ui/states/LoadingLines";

/** 名字 atlhyper 只是它在 Claude Code 里的叫法（下一步要在 /mcp 里选它） */
const claudeCodeCommand = (endpoint: string) => `claude mcp add --transport http atlhyper ${endpoint}`;

export function HowToConnectCard({ userId }: { userId: number }) {
  const { t } = useI18n();
  const h = t.ui.programs.how;
  const query = useQuery(ownProgramsQuery(userId));
  const data = query.data;
  return (
    <Frame title={h.title} aside={h.aside} connected={(data?.programs.length ?? 0) > 0}>
      {!data && !query.isError && <LoadingLines lines={3} />}
      {query.isError && !data && <CardBody><Note tone="warn">{t.ui.programs.list.loadFailed}</Note></CardBody>}
      {data && <CardBody>
        {data.enabled ? (
          <div className="col" style={{ gap: 14 }}>
            <section className="col" style={{ gap: 6 }}>
              <h3 className="sm w5">{h.endpoint}</h3>
              <CopyLine text={data.endpoint} failed={h.copyFailed} />
            </section>
            <section className="col" style={{ gap: 6 }}>
              <h3 className="sm w5">{h.web}</h3>
              <ol className="steps-text sm">{h.webSteps.map((s) => <li key={s}>{s}</li>)}</ol>
            </section>
            <section className="col" style={{ gap: 6 }}>
              <h3 className="sm w5">{h.code}</h3>
              <ol className="steps-text sm">
                <li>{h.codeSteps[0]}<CopyLine text={claudeCodeCommand(data.endpoint)} failed={h.copyFailed} /></li>
                <li>{h.codeSteps[1]}</li>
              </ol>
            </section>
            <p className="sm mut">{h.others}</p>
          </div>
        ) : (
          <Note>{h.off}</Note>
        )}
      </CardBody>}
    </Frame>
  );
}

/** 已经连着程序的人很少再看步骤：收成一行；还没连过的摊开着 */
function Frame({ title, aside, connected, children }: { title: string; aside: string; connected: boolean; children: ReactNode }) {
  return connected ? <FoldCard title={title} summary={aside}>{children}</FoldCard> : <Card className="c12" title={title} aside={<span>{aside}</span>}>{children}</Card>;
}
