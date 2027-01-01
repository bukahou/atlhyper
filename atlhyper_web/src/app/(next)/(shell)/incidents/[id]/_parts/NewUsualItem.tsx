"use client";

/**
 * 「怎么办」里的一条「就当新的平时」：一直没回到原来水平的事件，满一天后人可以认下现在的水平；认过了的写谁认的、认的是多少，旁边能撤回。
 * 能不能认、看的人能不能点（action）、是哪几项都由后端给；不是这一类事件时为 null，不显示。
 */
import { subjectNameOf } from "@/lib/incident/object-name";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { aloneOf, levelText, newUsualText, worseText } from "@/lib/incident/worse-than-usual";
import { incidentNewUsualMutation } from "@/queries/aiops";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { durationLabel } from "@/ui/incidents/format";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn } from "@/ui/primitives/basic";

export function NewUsualItem({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.incidentPage.newUsual;
  const m = useMutation(incidentNewUsualMutation(x.id));
  const [asking, setAsking] = useState(false);
  const v = x.newUsual;
  if (!v) return null;
  const worse = t.aiops.detail.worse;
  const units = t.ui.services.units;
  const time = (iso: string) => shortDateTime(iso, now);
  const text = newUsualText(v, s, {
    time,
    levels: v.items.map((i) => levelText(i.usual, worse, units)).join(s.sep),
    names: v.blockers.map((b) => t.aiops.detail.signalName[b as keyof typeof t.aiops.detail.signalName] ?? b).join(s.sep),
    lasting: durationLabel(Math.max(0, Math.round((now.getTime() - Math.min(...v.items.map((i) => Date.parse(i.usual.since)))) / 1000)), t.ui.incidents.duration),
  });
  const fail = (e: unknown) => {
    setAsking(false);
    toast.error(isAxiosError(e) && e.response?.status === 409 ? s.changed : s.failed);
  };
  const group = x.coGroup && x.coGroup.size > 1 ? x.coGroup.size - 1 : 0;
  return (
    <>
      <p>{text}</p>
      {v.action === "accept" && (
        <Btn small onClick={() => setAsking(true)}>
          {s.accept}
        </Btn>
      )}
      {v.action === "undo" && (
        <Btn small disabled={m.isPending} onClick={() => m.mutate({ kind: "undo" }, { onSuccess: () => toast(s.undone), onError: fail })}>
          {s.undo}
        </Btn>
      )}
      {asking && (
        <Modal
          title={s.confirm.title}
          onClose={() => setAsking(false)}
          footer={
            <ModalActions
              onCancel={() => setAsking(false)}
              confirm={s.accept}
              pending={m.isPending}
              onConfirm={() =>
                m.mutate(
                  { kind: "accept", items: v.items.map((i) => ({ entityKey: i.entityKey, metric: i.metric, operation: aloneOf(i.usual)?.name, now: i.usual.now ?? 0 })) },
                  {
                    onSuccess: () => {
                      toast(s.done);
                      setAsking(false);
                    },
                    onError: fail,
                  },
                )
              }
            />
          }
        >
          <p>{s.confirm.items}</p>
          <ul>
            {v.items.map((i) => (
              <li key={`${i.entityKey}|${i.metric}|${aloneOf(i.usual)?.name ?? ""}`}>{worseText(i.usual, worse, units, time(i.usual.since))}</li>
            ))}
          </ul>
          <p>{s.confirm.rules}</p>
          {x.root && <p>{fill(s.confirm.root, { root: subjectNameOf(x.root, t.ui.what) })}</p>}
          {x.linkedCount > 0 && <p>{fill(s.confirm.impacted, { n: x.linkedCount })}</p>}
          {group > 0 && <p>{fill(s.confirm.group, { n: group })}</p>}
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </Modal>
      )}
    </>
  );
}
