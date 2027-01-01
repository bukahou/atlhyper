"use client";

/**
 * 发送记录点开看「发出去的内容」：点开时才取（后端存的与发给接收人的完全相同）；没存过正文的写明。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { notifyDeliveryMessageQuery } from "@/queries/notify";
import { fill } from "@/lib/format/template";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function DeliveryMessage({ id }: { id: number }) {
  const { t } = useI18n();
  const u = t.ui.notify;
  const [open, setOpen] = useState(false);
  const message = useQuery(notifyDeliveryMessageQuery(id, open));
  return (
    <details className="xs mut2" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>{u.showMessage}</summary>
      {open && (
        <QueryBlock query={message}>
          {(m) =>
            m.stored ? (
              <>
                <div>{fill(u.messageSubject, { subject: m.subject })}</div>
                <pre className="mono" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere", margin: "4px 0 0" }}>{m.body}</pre>
              </>
            ) : (
              <div>{u.messageNotStored}</div>
            )
          }
        </QueryBlock>
      )}
    </details>
  );
}
