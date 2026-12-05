"use client";

/**
 * 一步工具结果没给出来时的那句话；没交给 AI 且后端给了对象时，附「到资源页查看」（提问页与事件的调查过程共用）。
 */
import type { ToolWithheld } from "@/types/ai-chat";
import { useI18n } from "@/i18n/context";
import { UiLink } from "@/ui/primitives/basic";
import { withheldText, withheldViewHref } from "./withheld";

export function WithheldNote({ withheld, lead }: { withheld: ToolWithheld; lead?: string }) {
  const { t } = useI18n();
  const s = t.ui.ask.withheld;
  const href = withheldViewHref(withheld);
  return (
    <span className="xs mut2">
      {lead}
      {withheldText(s, withheld)}
      {href && (
        <>
          {" · "}
          <UiLink href={href}>{s.viewAt}</UiLink>
        </>
      )}
    </span>
  );
}
