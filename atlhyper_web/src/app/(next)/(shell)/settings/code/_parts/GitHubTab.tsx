"use client";

/**
 * 「GitHub」页签：连接（GitHub App，只读）与安装范围里的仓库。要 github.manage：整页是演示数据时这里也是演示数据；
 * 整页是真实数据（有 code.read）而没有 github.manage 时锁着（⛔ 不在真实数据的页面里放演示数据）。
 * 安装 App 后 GitHub 回跳到已配置的回调地址（/auth/github/callback），再回到这一页签。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { connectGitHubMutation, disconnectGitHubMutation, githubConnectionQuery, githubReposQuery } from "@/queries/github";
import { MOCK_AUTHORIZED_REPOS, MOCK_GITHUB_CONNECTION } from "@/mock/github/data";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { AiLine, Card, Kv } from "@/ui/primitives/layout";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Locked, LockedAction } from "@/ui/states/Locked";
import { ReposCard } from "./ReposCard";

type Connection = typeof MOCK_GITHUB_CONNECTION;

export function GitHubTab({ demo, canManage }: { demo: boolean; canManage: boolean }) {
  const { t } = useI18n();
  const g = t.ui.github;
  const connection = useQuery(githubConnectionQuery(canManage));
  const configured = connection.data?.configured ?? false;
  const connected = connection.data?.connected ?? false;
  const repos = useQuery(githubReposQuery(canManage, connected));
  const connect = useMutation(connectGitHubMutation());
  const disconnect = useMutation(disconnectGitHubMutation());
  const [confirmDisconnect, setConfirmDisconnect] = useState(false);
  const failed = () => toast(`${t.ui.common.failedPrefix}${t.githubPage.saveFailed}`);
  const startConnect = () =>
    connect.mutate(undefined, {
      onSuccess: (result) => {
        if (!result?.connected && result?.authUrl) window.location.href = result.authUrl;
      },
      onError: failed,
    });
  // 还没连：连接放在最前面那条上；连着时断开放在卡片最后
  const connectButton = canManage && configured && !connected && <Btn small variant="primary" onClick={startConnect} disabled={connect.isPending}>{g.connect}</Btn>;
  const disconnectButton = canManage ? <Btn small variant="ghost" onClick={() => setConfirmDisconnect(true)}>{g.disconnect}</Btn> : <LockedAction need="github.manage">{g.disconnect}</LockedAction>;

  const body = (c: Connection, list: Parameters<typeof ReposCard>[0]["repos"] | null) => (
    <>
      {!c.connected && (
        <AiLine action={connectButton}>
          <b>{g.lead}</b>
          {t.ui.join.sentence}
          {g.leadBody}
        </AiLine>
      )}
      <Card title={g.connection} aside={<><span>{g.connectionAside}</span>{c.connected && <Hint><b className="w5">{g.lead}</b>{t.ui.join.sentence}{g.leadBody}</Hint>}</>}>
        <div className="card-bd">
          {!c.configured ? (
            <p className="sm mut">{g.notConfiguredHint}</p>
          ) : c.connected ? (
            <>
            <Kv
              rows={[
                [g.status, <Tag tone="ok" key="s">{g.connected}</Tag>],
                [g.installedOn, <span className="mono" key="o">{c.accountLogin}</span>],
                [g.access, g.accessValue],
              ]}
            />
            <div className="row gh-end"><span className="end">{disconnectButton}</span></div>
            </>
          ) : (
            <p className="sm mut">{g.notConnectedHint}</p>
          )}
        </div>
      </Card>
      {list && <ReposCard repos={list} />}
    </>
  );

  if (!demo && !canManage) return <Card title={g.connection}><Locked need="github.manage" /></Card>;
  return (
    <>
      {canManage ? (
        <QueryBlock query={connection}>
          {(c) => (c.connected ? <QueryBlock query={repos}>{(list) => body(c, list)}</QueryBlock> : body(c, null))}
        </QueryBlock>
      ) : (
        body(MOCK_GITHUB_CONNECTION, MOCK_AUTHORIZED_REPOS)
      )}
      {confirmDisconnect && (
        <ConfirmModal
          danger
          title={g.disconnectTitle}
          confirm={g.disconnect}
          pending={disconnect.isPending}
          onClose={() => setConfirmDisconnect(false)}
          onConfirm={() =>
            disconnect.mutate(undefined, {
              onSuccess: () => {
                toast(g.disconnected);
                setConfirmDisconnect(false);
              },
              onError: failed,
            })
          }
        >
          <p className="sm mut">{g.disconnectBody}</p>
        </ConfirmModal>
      )}
    </>
  );
}
