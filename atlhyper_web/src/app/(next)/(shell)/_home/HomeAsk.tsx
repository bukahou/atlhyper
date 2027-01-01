"use client";

/**
 * 总览的提问框与几个现成的问题：紧跟在「现在有没有事」后面，点了带着问题去提问页。有事件时，现成的问题问的是那一件。
 * 没有权限提问、没有给对话分配模型时只写一句，不留一个用不了的框
 */
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { OverviewBrief } from "@/api/insight";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { conversationListQuery } from "@/queries/ai-chat";
import { useAuthStore } from "@/store/authStore";
import { AskBox } from "@/ui/ask/AskBox";
import { setAskDraft } from "@/ui/ask/pending";
import { fill } from "@/lib/format/template";
import { useLockText } from "@/ui/hooks/useLockText";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

/** brief 还没取到时只有框，没有现成的问题；about：现成的问题问的是哪一起（编号与它说的那句） */
export function HomeAsk({ brief: b, about }: { brief?: OverviewBrief; about?: { id: string; subject: string } }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const s = t.ui.ask;
  const text = usePhraseText();
  const router = useRouter();
  const can = useCan();
  const ready = useSessionReady();
  const accessFailed = useAuthStore((st) => st.meFailures > 0);
  const lock = useLockText("ai.chat", "do");
  const chats = useQuery(conversationListQuery(can("ai.chat")));
  if (!can("ai.chat") && (!ready || accessFailed)) return null; // 还不知道有没有权限（主控连不上）：不说要什么权限
  if (!can("ai.chat")) return <Unable>{fill(h.askLocked, { need: lock.need })}</Unable>;
  if (chats.data?.chatReady === false) {
    return (
      <Unable>
        {can("ai.settings.write") ? <>{s.notReady} <UiLink className="ed-link" href={paths.settings("ai")}>{s.settings}</UiLink></> : `${s.notReady}${s.notReadyAskAdmin}`}
      </Unable>
    );
  }
  const go = (q: string) => {
    setAskDraft(q);
    router.push(paths.ask());
  };
  const draftOf = (q: string) => (about ? fill(h.askAbout, { ...about, q }) : q);
  return (
    <div className="hero-ask">
      <AskBox placeholder={about ? h.askPlaceholderNow : h.askPlaceholder} onSend={(q) => go(draftOf(q))} />
      {b && (
        <div className="chips">
          {b.suggestions.map((x) => (
            <UiLink key={x.code} className="chip" href={paths.ask()} onClick={() => setAskDraft(draftOf(text(x)))}>
              {text(x)}
            </UiLink>
          ))}
        </div>
      )}
    </div>
  );
}

const Unable = ({ children }: { children: React.ReactNode }) => (
  <p className="hero-ask off"><Icon name="lock" /><span>{children}</span></p>
);
