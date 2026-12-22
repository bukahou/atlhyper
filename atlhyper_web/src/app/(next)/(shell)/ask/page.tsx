"use client";

/**
 * 新建调查（/ask）：一句话提问、几个建议的问题、最近的调查。建好对话后跳到回答页，问题在内存里交过去（不进网址）。
 * 要 ai.chat；AI 还没给对话分配模型时说明并链到设置。
 */
import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useAuthStore } from "@/store/authStore";
import { aiChatReadinessQuery, conversationListQuery, conversationRetentionNote, createConversationMutation } from "@/queries/ai-chat";
import { AskBox } from "@/ui/ask/AskBox";
import { clearAskDraft, readAskDraft, setPendingQuestion } from "@/ui/ask/pending";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Skeleton, UiLink } from "@/ui/primitives/basic";
import { Icon, type IconName } from "@/ui/primitives/icons";
import { AccessPending } from "@/ui/states/Connection";
import { Locked } from "@/ui/states/Locked";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";

export default function AskNewPage() {
  const { t } = useI18n();
  const s = t.ui.ask;
  useCrumbs([{ label: s.crumb }]);
  const can = useCan();
  const ready = useSessionReady();
  const accessFailed = useAuthStore((st) => st.meFailures > 0);
  const canChat = can("ai.chat");
  const readiness = useQuery(aiChatReadinessQuery(canChat));
  const chatReady = canChat && readiness.data?.chatReady === true;
  const list = useQuery(conversationListQuery(chatReady));
  const retentionNote = conversationRetentionNote(list.data?.retentionDays, s.autoDelete);
  const { clusterId } = useCurrentCluster();
  const router = useRouter();
  const create = useMutation(createConversationMutation());
  const now = useNow(60_000);
  const [initial] = useState(readAskDraft);
  useEffect(() => clearAskDraft, []);

  const ask = (q: string) =>
    create.mutate(
      { clusterId, title: q },
      {
        onSuccess: (c) => {
          setPendingQuestion(String(c.id), q);
          router.push(paths.askConversation(c.id));
        },
        onError: () => toast.error(s.createFailed),
      },
    );

  if (!ready) {
    return (
      <main className="content">
        <div className="c12 askn">
          {accessFailed ? <AccessPending /> : <Skeleton width="60%" />}
        </div>
      </main>
    );
  }
  if (!canChat) {
    return (
      <main className="content">
        <div className="c12 askn">
          <Locked need="ai.chat" />
        </div>
      </main>
    );
  }
  return (
    <main className="content">
      <div className="c12 askn">
        <span className="aitag">
          <Icon name="spark" />
          {s.aitag}
        </span>
        <h1>{s.title}</h1>
        <p className="mut">{s.desc}</p>
        {readiness.data && !chatReady ? (
          <div className="row wrap">
            <span className="mut2">{s.notReady}</span>
            <Btn small href={paths.settings("ai")}>{s.settings}</Btn>
          </div>
        ) : (
          <>
            <AskBox placeholder={s.placeholder} initial={initial} busy={create.isPending} disabled={!chatReady} onSend={ask} />
            <div className="sug-grid">
              {s.suggestions.map((x) => (
                <button key={x.q} type="button" className="sug" onClick={() => chatReady && ask(x.q)} disabled={!chatReady || create.isPending}>
                  <Icon name={x.icon as IconName} />
                  <b>{x.q}</b>
                  <span>{x.sub}</span>
                </button>
              ))}
            </div>
          </>
        )}
        <h2 className="askn-h">{s.recent}</h2>
        <div className="card">
          {!list.data ? (
            <div className="empty">{list.isError ? t.ui.states.loadFailed : t.ui.states.loading}</div>
          ) : list.data.conversations.length === 0 ? (
            <div className="empty">{s.noRecent}</div>
          ) : (
            list.data.conversations.slice(0, 8).map((c) => (
              <UiLink key={c.id} className="recent" href={paths.askConversation(c.id)}>
                <Icon name="spark" />
                <b title={c.title}>{c.title}</b>
                <span>{fill(s.recentMeta, { time: shortDateTime(c.updatedAt, now), n: c.messageCount })}</span>
              </UiLink>
            ))
          )}
        </div>
        {retentionNote && <p className="sm mut2">{retentionNote}</p>}
      </div>
    </main>
  );
}
