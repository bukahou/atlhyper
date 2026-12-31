"use client";

/**
 * 复盘的编辑：四段正文、可以更好的（一条一行）、后续要做的（每条可指定负责人；已有的链接保留）。
 * 长度与条数由后端判，不合格时提示检查。已经指定的人不在取到的名单里（没取到、还在取、不再能管事件）时照样列出来，不画成没人领。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { Postmortem, PostmortemActionItem, PostmortemSections } from "@/api/postmortem";
import { useI18n } from "@/i18n/context";
import { notFetched } from "@/lib/view-error";
import { assignableQuery } from "@/queries/aiops";
import { updatePostmortemMutation } from "@/queries/postmortem";
import { Btn } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { LoadFailed } from "@/ui/states/LoadFailed";

const SECTIONS = ["summary", "impact", "rootCause", "recovery"] as const;

export function PostmortemEditor({ p, onDone }: { p: Postmortem; onDone: () => void }) {
  const { t } = useI18n();
  const s = t.ui.incidents.postmortem;
  const people = useQuery(assignableQuery(true));
  const users = people.data ?? [];
  const save = useMutation(updatePostmortemMutation());
  const [sections, setSections] = useState<PostmortemSections>(p.sections);
  const [items, setItems] = useState<PostmortemActionItem[]>(p.actionItems);
  const setImprovement = (i: number, v: string) => setSections({ ...sections, improvements: sections.improvements.map((x, j) => (j === i ? v : x)) });
  const setItem = (i: number, patch: Partial<PostmortemActionItem>) => setItems(items.map((x, j) => (j === i ? { ...x, ...patch } : x)));

  const submit = () =>
    save.mutate(
      { id: p.incidentId, update: { sections: { ...sections, improvements: sections.improvements.map((x) => x.trim()).filter(Boolean) }, actionItems: items.filter((x) => x.text.trim()) } },
      {
        onSuccess: () => {
          toast(s.savedToast);
          onDone();
        },
        onError: (e) => {
          const code = isAxiosError(e) ? e.response?.data?.code : undefined;
          toast.error((typeof code === "string" && s.errors[code]) || s.failed);
        },
      },
    );

  return (
    <div className="pm-edit">
      {SECTIONS.map((k) => (
        <Field key={k} label={s.sections[k]}>
          <textarea className="input" rows={3} maxLength={2000} value={sections[k]} onChange={(e) => setSections({ ...sections, [k]: e.target.value })} />
        </Field>
      ))}
      <Field label={s.sections.improvements}>
        <div className="pm-rows">
          {sections.improvements.map((x, i) => (
            <span key={i} className="row">
              <input className="input" maxLength={300} value={x} placeholder={s.improvementPlaceholder} onChange={(e) => setImprovement(i, e.target.value)} />
              <Btn small onClick={() => setSections({ ...sections, improvements: sections.improvements.filter((_, j) => j !== i) })}>{s.remove}</Btn>
            </span>
          ))}
          <span>
            <Btn small icon="plus" onClick={() => setSections({ ...sections, improvements: [...sections.improvements, ""] })}>{s.addItem}</Btn>
          </span>
        </div>
      </Field>
      <Field label={s.actionItems}>
        <div className="pm-rows">
          {items.map((it, i) => (
            <span key={i} className="row">
              <input className="input" maxLength={300} value={it.text} placeholder={s.itemPlaceholder} onChange={(e) => setItem(i, { text: e.target.value })} />
              <select className="input pm-owner" value={it.ownerUserId ?? ""} aria-label={s.owner} onChange={(e) => setItem(i, { ownerUserId: e.target.value ? Number(e.target.value) : null })}>
                <option value="">{s.noOwner}</option>
                {it.ownerUserId !== null && !users.some((u) => u.id === it.ownerUserId) && <option value={it.ownerUserId}>{it.ownerName || t.ui.incidents.owner.someone}</option>}
                {users.map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
              </select>
              <Btn small onClick={() => setItems(items.filter((_, j) => j !== i))}>{s.remove}</Btn>
            </span>
          ))}
          {notFetched(people) && <LoadFailed query={people} line what={t.ui.states.notFetched.people} />}
          <span>
            <Btn small icon="plus" onClick={() => setItems([...items, { text: "", ownerUserId: null, ownerName: "", link: null }])}>{s.addItem}</Btn>
          </span>
        </div>
      </Field>
      <span className="row end">
        <Btn small onClick={onDone}>{t.ui.common.cancel}</Btn>
        <Btn small variant="primary" disabled={save.isPending} onClick={submit}>{t.ui.common.save}</Btn>
      </span>
    </div>
  );
}
