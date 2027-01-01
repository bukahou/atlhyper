"use client";

/** 退出别处的登录：这台留着，连着的外部程序一起断开。用密码、用外部账号登录的都有 */
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { viewErrorCode } from "@/lib/view-error";
import { endOtherLoginsMutation } from "@/queries/programs";
import { ProgramsKeptNote } from "@/ui/account/ProgramsKeptNote";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Note } from "@/ui/primitives/layout";

export function OtherLoginsCard() {
  const { t } = useI18n();
  const o = t.ui.account.otherLogins;
  const end = useMutation(endOtherLoginsMutation());
  return (
    <Card className="c12" title={o.title}>
      <CardBody>
        <div className="col" style={{ gap: 12 }}>
          <p className="sm mut">{o.body}</p>
          <span>
            <Btn disabled={end.isPending} onClick={() => end.mutate()}>{end.isPending ? t.ui.common.working : o.end}</Btn>
          </span>
          {end.isSuccess && <Note icon="check">{end.data.endedSessions > 0 ? fill(o.ended, { n: end.data.endedSessions }) : o.none}</Note>}
          {end.data?.programsKept && <ProgramsKeptNote />}
          {end.isError && <Note tone="warn" icon="alert">{viewErrorCode(end.error) === "sessions_kept" ? o.kept : o.failed}</Note>}
        </div>
      </CardBody>
    </Card>
  );
}
