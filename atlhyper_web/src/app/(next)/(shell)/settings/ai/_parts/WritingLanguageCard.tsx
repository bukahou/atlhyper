"use client";

/**
 * 「后台用什么语言写」：通知、邮件、后台调查、复盘起草、后台摘要按它写（对话跟提问人的界面语言）。
 * 可选项与现在的语言都由后端给；能改的人点别的语言直接保存（改了只影响之后发的通知、之后开始的调查与复盘）。
 */
import type { AIWritingLanguage } from "@/api/ai-writing-language";
import { useI18n } from "@/i18n/context";
import { Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";

export function WritingLanguageCard({ setting, canWrite, pending, onPick }: { setting: AIWritingLanguage; canWrite: boolean; pending: boolean; onPick: (language: string) => void }) {
  const { t } = useI18n();
  const s = t.ui.ai.writing;
  return (
    <Card title={s.title} aside={<Hint>{s.aside}{t.ui.join.stop}{t.ui.join.sentence}{s.desc}</Hint>}>
      <div className="lvls langs">
        {setting.options.map((code) => {
          const on = setting.language === code;
          return (
            <button key={code} type="button" className={`lvl${on ? " on" : ""}`} disabled={!canWrite || on || pending} onClick={() => onPick(code)} aria-pressed={on}>
              <b>
                {s.names[code] ?? code}
                {on && <Tag tone="acc">{s.now}</Tag>}
                {code === setting.default && <Tag>{s.default}</Tag>}
              </b>
            </button>
          );
        })}
      </div>
    </Card>
  );
}
