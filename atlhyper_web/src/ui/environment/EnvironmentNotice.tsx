"use client";

/**
 * 总览最上面那一条：这个集群还有几样数据没收到。有要做的才出现（后端判），点了到环境体检那一页；
 * 登录的人可以「先不管」：记在账号上，以后缺了别的照样出来
 */
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { dismissEnvironmentMutation, environmentBriefQuery } from "@/queries/environment";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { Btn, Dot, UiLink } from "@/ui/primitives/basic";
import { useEnvironmentText } from "./useEnvironmentText";

export function EnvironmentNotice({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const e = t.ui.environment;
  const { nameOf } = useEnvironmentText();
  const query = useQuery(environmentBriefQuery(clusterId));
  const dismiss = useMutation(dismissEnvironmentMutation());
  const notice = query.data?.notice;
  if (!notice) return null; // 没有要做的、还没取到、取不到：都不占地方，体检页自己会说
  const items = notice.items.map((key) => nameOf(key)).join(t.ui.join.list);
  return (
    <div className="env-bar c12" role="status">
      <Dot tone="warn" />
      <p>{fill(e.notice, { cluster: clusterId, n: notice.items.length, items })}</p>
      <UiLink href={paths.environment()}>{e.noticeOpen}</UiLink>
      {notice.canDismiss && (
        <Btn small variant="ghost" disabled={dismiss.isPending} onClick={() => dismiss.mutate({ clusterId, items: notice.items })}>
          {e.dismiss}
        </Btn>
      )}
      {dismiss.isError && <span className="hot">{e.dismissFailed}</span>}
    </div>
  );
}
