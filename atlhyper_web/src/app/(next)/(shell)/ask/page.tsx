"use client";

/**
 * 新建调查（/ask）：一句话提问、几个建议的问题、最近的调查。建好对话后跳到回答页，问题在内存里交过去（不进网址）。
 * 要 ai.chat；AI 还没给对话分配模型时说明并链到设置。
 */
import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useAuthStore } from "@/store/authStore";
import { conversationListQuery, conversationRetentionNote, createConversationMutation } from "@/queries/ai-chat";
import { AskBox } from "@/ui/ask/AskBox";
import { clearAskDraft, readAskDraft, setPendingQuestion } from "@/ui/ask/pending";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Skeleton, UiLink } from "@/ui/primitives/basic";
import { Icon, type IconName } from "@/ui/primitives/icons";
import { AccessPending } from "@/ui/states/Connection";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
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
  const list = useQuery(conversationListQuery(canChat));
  // 只有后端说了没分配模型才不给问；列表没取到时照常给问
  const notReady = list.data?.chatReady === false;
  const retentionNote = conversationRetentionNote(list.data?.retentionDays, s.autoDelete);
  const { clusterId } = useCurrentCluster();
  const router = useRouter();
  const create = useMutation(createConversationMutation());
  // 一次只建一个对话：按下的那一刻就记下（按钮变灰要等下一次渲染），建好之后到跳走之前也不能再点；没建成的可以重问
  const asked = useRef(false);
  const asking = create.isPending || create.isSuccess;
  const now = useNow(60_000);
  const [initial] = useState(readAskDraft);
  useEffect(() => clearAskDraft, []);

  const ask = (q: string) => {
    if (asked.current) return;
    asked.current = true;
    create.mutate(
      { clusterId, title: q },
      {
        onSuccess: (c) => {
          setPendingQuestion(String(c.id), q);
          router.push(paths.askConversation(c.id));
        },
        onError: () => {
          asked.current = false;
          toast.error(s.createFailed);
        },
      },
    );
  };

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
        {notReady ? (
          <div className="row wrap">
            <span className="mut2">{can("ai.settings.write") ? s.notReady : `${s.notReady}${s.notReadyAskAdmin}`}</span>
            {can("ai.settings.write") && <Btn small href={paths.settings("ai")}>{s.settings}</Btn>}
          </div>
        ) : (
          <>
            <AskBox placeholder={s.placeholder} initial={initial} busy={asking} onSend={ask} />
            <div className="sug-grid">
              {s.suggestions.map((x) => (
                <button key={x.q} type="button" className="sug" onClick={() => ask(x.q)} disabled={asking}>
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
          <QueryBlock query={list} isEmpty={(d) => d.conversations.length === 0} empty={s.noRecent}>
            {(d) =>
              d.conversations.slice(0, 8).map((c) => (
                <UiLink key={c.id} className="recent" href={paths.askConversation(c.id)}>
                  <Icon name="spark" />
                  <b title={c.title}>{c.title}</b>
                  <span>{fill(s.recentMeta, { time: shortDateTime(c.updatedAt, now), n: c.messageCount })}</span>
                </UiLink>
              ))
            }
          </QueryBlock>
        </div>
        {retentionNote && <p className="sm mut2">{retentionNote}</p>}
      </div>
    </main>
  );
}
