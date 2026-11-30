"use client";

/**
 * 设置 · GitHub：说明、连接、能看到的仓库（对应的服务、默认分支最近一次提交、编辑对应）。
 * 需要 github.manage；没有时整页演示数据 + 横幅。安装 App 后 GitHub 回跳到已配置的回调地址（旧界面的回调页）。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { GitHubRepo } from "@/api/github";
import { useI18n } from "@/i18n/context";
import { connectGitHubMutation, disconnectGitHubMutation, githubConnectionQuery, githubReposQuery } from "@/queries/github";
import { MOCK_AUTHORIZED_REPOS, MOCK_GITHUB_CONNECTION } from "@/mock/github/data";
import { Btn, Tag } from "@/ui/primitives/basic";
import { AiLine, Card, Kv } from "@/ui/primitives/layout";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { ReposCard } from "./_parts/ReposCard";
import { ServicesModal } from "./_parts/ServicesModal";

type Connection = typeof MOCK_GITHUB_CONNECTION;

export default function GitHubSettingsPage() {
  const { t } = useI18n();
  const g = t.ui.github;
  const mode = useSettingsMode("github.manage");
  const real = mode === "real";
  const connection = useQuery(githubConnectionQuery(real));
  const configured = connection.data?.configured ?? false;
  const connected = connection.data?.connected ?? false;
  const repos = useQuery(githubReposQuery(real, connected));
  const connect = useMutation(connectGitHubMutation());
  const disconnect = useMutation(disconnectGitHubMutation());
  const [editing, setEditing] = useState<GitHubRepo | null>(null);
  const [confirmDisconnect, setConfirmDisconnect] = useState(false);
  const failed = () => toast(`${t.ui.common.failedPrefix}${t.githubPage.saveFailed}`);

  const startConnect = () =>
    connect.mutate(undefined, {
      onSuccess: (result) => {
        if (!result?.connected && result?.authUrl) window.location.href = result.authUrl;
      },
      onError: failed,
    });
  const actions = !real ? (
    <LockedAction need="github.manage">{g.disconnect}</LockedAction>
  ) : connection.data === undefined || !configured ? undefined : connected ? (
    <Btn small onClick={() => setConfirmDisconnect(true)}>{g.disconnect}</Btn>
  ) : (
    <Btn small variant="primary" onClick={startConnect} disabled={connect.isPending}>{g.connect}</Btn>
  );

  const body = (c: Connection, list: GitHubRepo[] | null) => (
    <>
      <AiLine>
        <b>{g.lead}</b>
        {g.leadBody}
      </AiLine>
      <Card title={g.connection} aside={<span>{g.connectionAside}</span>}>
        <div className="card-bd">
          {!c.configured ? (
            <p className="sm mut">{g.notConfiguredHint}</p>
          ) : c.connected ? (
            <Kv
              rows={[
                [g.status, <Tag tone="ok" key="s">{g.connected}</Tag>],
                [g.installedOn, <span className="mono" key="o">{c.accountLogin}</span>],
                [g.access, g.accessValue],
              ]}
            />
          ) : (
            <p className="sm mut">{g.notConnectedHint}</p>
          )}
        </div>
      </Card>
      {list && <ReposCard repos={list} real={real} onEdit={setEditing} />}
    </>
  );

  return (
    <SettingsFrame section="github" mode={mode} actions={actions}>
      {real ? (
        <QueryBlock query={connection}>
          {(c) => (c.connected ? <QueryBlock query={repos}>{(list) => body(c, list)}</QueryBlock> : body(c, null))}
        </QueryBlock>
      ) : (
        body(MOCK_GITHUB_CONNECTION, MOCK_AUTHORIZED_REPOS)
      )}
      {editing && <ServicesModal repo={editing} onClose={() => setEditing(null)} />}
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
    </SettingsFrame>
  );
}
