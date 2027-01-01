"use client";

/**
 * 一次调查（/ask/{id}）：一问一答排下来——问题、查了哪些数据（每一步查了什么、哪个对象，原始结果收起来）、结论（Markdown）与「你还可以」；
 * 右侧是最近一个回答引用的数据；
 * 正在输出时显示进行中的步骤与回答；底部可以接着问。从新建调查页跳过来时，把交过来的问题发出去（只发一次）。
 */
import { useEffect, useRef, useState } from "react";
import { useParams, useRouter } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { aiCodeMessage } from "@/lib/ai/ai-error";
import { budgetExhaustedText } from "@/lib/ai/ai-budget-text";
import { isNotFound } from "@/lib/view-error";
import { useCan } from "@/hooks/useCan";
import { useChatStream } from "@/hooks/useChatStream";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useAuthStore } from "@/store/authStore";
import { conversationListQuery, conversationMessagesQuery, deleteConversationMutation } from "@/queries/ai-chat";
import { AnswerFigure } from "@/ui/ask/AnswerFigure";
import { AnswerActions, RefsAside } from "@/ui/ask/AnswerRefs";
import { AskBox } from "@/ui/ask/AskBox";
import { Markdown } from "@/ui/ask/Markdown";
import { takePendingQuestion } from "@/ui/ask/pending";
import { liveTurn, turnsOf, type ThreadTurn } from "@/ui/ask/thread";
import { WithheldNote } from "@/ui/ask/WithheldNote";
import { EgressNote } from "@/ui/ask/EgressNote";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Skeleton } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { AccessPending } from "@/ui/states/Connection";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { Locked, LockedAction } from "@/ui/states/Locked";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/lib/paths";

function Turn({ turn, live, first }: { turn: ThreadTurn; live: boolean; first: boolean }) {
  const { t } = useI18n();
  const s = t.ui.ask.thread;
  const now = useNow(60_000);
  return (
    <section className="turn">
      <div className="th-q">
        {first && (
          <span className="aitag">
            <Icon name="spark" />
            {t.ui.ask.crumb}
          </span>
        )}
        {first ? <h1>{turn.question}</h1> : <h2 className="th-follow">{turn.question}</h2>}
        {turn.questionRedacted > 0 && <p className="xs mut2">{fill(s.questionRedacted, { n: turn.questionRedacted })}</p>}
        <p className="th-meta">{turn.steps.length > 0 ? fill(s.meta, { time: shortDateTime(turn.at, now), n: turn.steps.length }) : fill(s.metaNoTools, { time: shortDateTime(turn.at, now) })}</p>
      </div>
      {turn.steps.length > 0 && (
        <ol className="steps">
          {turn.steps.map((st) => (
            <li key={st.callId}>
              <Icon name={st.result === null ? "clock" : st.withheld ? "lock" : st.failed ? "x" : "check"} />
              <div>
                <b>
                  {t.ui.ask.tools[st.tool] ?? st.tool}
                  {st.target && <span className="mono"> · {st.target}</span>}
                </b>
                {st.result === null ? (
                  <span>{s.running}</span>
                ) : st.withheld ? (
                  <WithheldNote withheld={st.withheld} />
                ) : st.failed ? (
                  <span>{s.failedKinds[st.failureKind] ?? s.failed}</span>
                ) : (
                  // 工具返回的原始内容收起来，要看再展开
                  <details>
                    <summary className="xs mut2">{t.ui.ask.stepResult}</summary>
                    <span className="xs">{st.result}</span>
                  </details>
                )}
                {(st.redacted > 0 || st.narrowed) && <EgressNote redacted={st.redacted} narrowed={st.narrowed} />}
              </div>
              <em>{t.ui.ask.toolSources[st.tool] ?? ""}</em>
            </li>
          ))}
        </ol>
      )}
      {turn.notices.map((n) => (
        <p key={n} className="th-meta">
          {s.notices[n]}
        </p>
      ))}
      {(turn.answer || live || turn.figures.length > 0) && (
        <article className="ans">
          <h2>{s.answer}</h2>
          {turn.answer ? <Markdown text={turn.answer} /> : live && <Skeleton width="70%" />}
          {turn.figures.map((f) => (
            <AnswerFigure key={f.key} figure={f.figure} />
          ))}
          {turn.refs && <AnswerActions actions={turn.refs.actions} />}
          {turn.end && turn.end !== "answered" && <p className="mut2">{s.ends[turn.end]}</p>}
          {turn.incomplete && <p className="err-line">{s.incomplete}</p>}
        </article>
      )}
    </section>
  );
}

export function AskThreadPage() {
  const { t } = useI18n();
  const s = t.ui.ask;
  const id = useParams<{ id: string }>().id ?? "";
  const convId = /^\d+$/.test(id) ? Number(id) : null;
  const can = useCan();
  const ready = useSessionReady();
  const accessFailed = useAuthStore((st) => st.meFailures > 0);
  const canChat = can("ai.chat");
  const history = useQuery(conversationMessagesQuery(convId, canChat));
  const list = useQuery(conversationListQuery(canChat));
  // 只有后端说了没分配模型才不给问；列表没取到时照常给问
  const notReady = list.data?.chatReady === false;
  const { clusterId } = useCurrentCluster();
  const { stream, sendAndStream, stopStreaming } = useChatStream(clusterId);
  const title = list.data?.conversations.find((c) => c.id === convId)?.title ?? s.crumb;
  const router = useRouter();
  const remove = useMutation(deleteConversationMutation());
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  useCrumbs([{ label: s.crumb, href: paths.ask() }, { label: title }]);

  const mine = stream && stream.conversationId === convId ? stream : null;
  const messages = mine?.messagesWhileStreaming ?? history.data ?? [];
  const turns = turnsOf(messages);
  if (mine && mine.messagesWhileStreaming && turns.length > 0) {
    const last = turns[turns.length - 1];
    turns[turns.length - 1] = { ...liveTurn(last, mine.segments), key: last.key };
  }
  // 出错按后端给的码出当前语言的说明（不显示后端那句中文兜底）
  const errorSeg = mine?.segments.find((x) => x.type === "error");
  const error = errorSeg
    ? errorSeg.budget
      ? budgetExhaustedText(errorSeg.budget, t.aiops.ai, t.ui.ai.roles, (iso) => shortDateTime(iso, new Date()))
      : errorSeg.code
        ? aiCodeMessage(errorSeg.code, t.aiops.ai)
        : errorSeg.content || aiCodeMessage(undefined, t.aiops.ai)
    : undefined;
  // 右侧「引用的数据」跟着最近一个有引用的回答
  const sideRefs = [...turns].reverse().find((x) => x.refs)?.refs ?? null;
  const missing = convId === null || isNotFound(history.error);

  // 从新建调查页带过来的问题：消息历史取到后发一次
  const sent = useRef(false);
  useEffect(() => {
    if (sent.current || convId === null || !canChat || !history.isSuccess) return;
    sent.current = true;
    const q = takePendingQuestion(String(convId));
    if (q) sendAndStream(convId, q, history.data ?? []);
  }, [convId, canChat, history.isSuccess, history.data, sendAndStream]);

  if (!ready) {
    return (
      <main className="content thread">
        <div className="th-main">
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
    <main className="content thread">
      <div className="th-main">
        {!missing && history.isSuccess && !(turns.length === 0 && mine) && (
          <div className="th-actions">
            {can("ai.conversation.delete") ? (
              <Btn small disabled={!!mine?.streaming || remove.isPending} onClick={() => setConfirmingDelete(true)}>
                {s.thread.delete}
              </Btn>
            ) : (
              <LockedAction need="ai.conversation.delete">{s.thread.delete}</LockedAction>
            )}
          </div>
        )}
        {missing ? (
          <div className="empty">{s.thread.notFound}</div>
        ) : history.isSuccess && turns.length === 0 && !mine ? (
          // 建了对话、问题没发出去的：里面是空的，能接着问也能删
          <div className="empty">{s.thread.noQuestion}</div>
        ) : history.isPending ? (
          <Skeleton width="60%" />
        ) : !history.data && turns.length === 0 ? (
          <div className="card"><LoadFailed query={history} /></div>
        ) : (
          turns.map((turn, i) => <Turn key={turn.key} turn={turn} first={i === 0} live={!!mine?.streaming && i === turns.length - 1} />)
        )}
        {mine?.stopped && <p className="mut2">{s.thread.stopped}</p>}
        {/* 流里的这一轮还没换成历史时由流的状态写；换成历史后由那一轮自己写（随回答存下的码） */}
        {mine && !mine.streaming && mine.messagesWhileStreaming && mine.end && mine.end !== "answered" && <p className="mut2">{s.thread.ends[mine.end]}</p>}
        {mine?.notSaved && !mine.streaming && <p className="err-line">{s.thread.notSaved}</p>}
        {error && <p className="err-line">{error}</p>}
        {mine?.stats && !mine.streaming && (
          <p className="th-meta">{fill(s.thread.usage, { rounds: mine.stats.rounds, tools: mine.stats.totalToolCalls, tokens: mine.stats.inputTokens + mine.stats.outputTokens })}</p>
        )}
        {/* 历史没取到时不给接着问：问了会接在看不见的上文后面 */}
        {convId !== null && !history.isError && (
          <AskBox
            className="float"
            placeholder={notReady ? s.notReady : s.followUp}
            busy={!!mine?.streaming}
            disabled={notReady || history.isPending}
            onSend={(q) => sendAndStream(convId, q, history.data ?? [])}
            onStop={stopStreaming}
          />
        )}
      </div>
      <RefsAside refs={sideRefs} />
      {confirmingDelete && convId !== null && (
        <ConfirmModal
          danger
          title={s.thread.deleteTitle}
          confirm={s.thread.delete}
          pending={remove.isPending}
          onClose={() => setConfirmingDelete(false)}
          onConfirm={() =>
            remove.mutate(convId, {
              onSuccess: () => {
                toast(s.thread.deleted);
                router.push(paths.ask());
              },
              onError: () => toast.error(s.thread.deleteFailed),
            })
          }
        >
          <p>{fill(s.thread.deleteBody, { title })}</p>
          <p className="mut2">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
    </main>
  );
}
