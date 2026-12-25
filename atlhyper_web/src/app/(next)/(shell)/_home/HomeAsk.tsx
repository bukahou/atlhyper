"use client";

/** 总览最下面：提问框与建议的问题，点了带着问题去提问页 */
import { useRouter } from "next/navigation";
import type { OverviewBrief } from "@/api/insight";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { AskBox } from "@/ui/ask/AskBox";
import { setAskDraft } from "@/ui/ask/pending";
import { fill } from "@/ui/format/template";
import { useLockText } from "@/ui/hooks/useLockText";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/ui/paths";
import { UiLink } from "@/ui/primitives/basic";

export function HomeAsk({ brief: b }: { brief: OverviewBrief }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
  const router = useRouter();
  const can = useCan();
  const askLock = useLockText("ai.chat", "do");
  const ask = (q: string) => {
    setAskDraft(q);
    router.push(paths.ask());
  };
  return (
    <section className="card c12">
      <div className="hero-ask">
        <AskBox placeholder={can("ai.chat") ? h.askPlaceholder : fill(h.askLocked, { need: askLock.need })} disabled={!can("ai.chat")} onSend={ask} />
        <div className="chips">
          {b.suggestions.map((s) => (
            <UiLink key={s.code} className="chip" href={paths.ask()} onClick={() => setAskDraft(text(s))}>
              {text(s)}
            </UiLink>
          ))}
        </div>
      </div>
    </section>
  );
}
