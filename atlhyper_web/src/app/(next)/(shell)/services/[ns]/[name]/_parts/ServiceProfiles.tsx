"use client";

/**
 * 服务详情「剖析」页签（S3）：一句结论 +「抓一次剖析」、火焰图（底色分自己的代码 / 库 / 停住的地方）、
 * 占得最多的、抓过的（点一条看那一次）。能抓哪些 Pod、结论与「占得最多的」都由后端给，这里只画。
 * 结果要 profiles.read（里面是函数名与代码结构），抓要 cluster.operate；现在抓不了时写明原因与怎么打开，抓过的照样列出。
 */
import { useState } from "react";
import { useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import type { ProfileSummary, ProfileTargets } from "@/api/profiles";
import { useI18n } from "@/i18n/context";
import { useProfileNoteText } from "@/ui/profiles/note-text";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { profileDetailQuery, profileListQuery, profileTargetsQuery } from "@/queries/profiles";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";
import { AiLine, Card, CardBody, Note } from "@/ui/primitives/layout";
import { Locked, LockedAction } from "@/ui/states/Locked";
import { useLockText } from "@/ui/hooks/useLockText";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ProfileCaptureModal } from "./ProfileCaptureModal";
import { ProfileHistory } from "./ProfileHistory";
import { ProfileView } from "./ProfileView";

function useNoteText() {
  const note = useProfileNoteText();
  return (x: ProfileSummary): string => note(x.note);
}

export function ServiceProfiles({
  namespace,
  service,
  env,
}: {
  namespace: string;
  service: string;
  /** 页面选的环境（空串 = 未标环境）；不带 = 不分环境 */
  env?: string;
}) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const svc = { clusterId, namespace, service, env };
  const canRead = can("profiles.read");
  const lockText = useLockText("profiles.read", "see");
  const targets = useQuery(profileTargetsQuery(svc));
  const list = useQuery(profileListQuery(svc, canRead));
  // ?profile=<编号>：从别处（如抓剖析的方案）直接打开那一次
  const [picked, setPicked] = useState<string | null>(useSearchParams().get("profile"));
  const [capturing, setCapturing] = useState(false);
  const items = list.data?.items ?? [];
  const current = picked ?? items[0]?.id ?? null;
  const detail = useQuery(profileDetailQuery(current, canRead));
  const noteText = useNoteText();

  const tg = targets.data;
  if (!tg) {
    return (
      <Card className="c12">
        <QueryBlock query={targets} requireCluster>
          {() => null}
        </QueryBlock>
      </Card>
    );
  }
  if (!tg.instrumented) {
    // 现在抓不了（认不出 Pod、没有剖析端口、副本为 0），抓过的照样能看
    return (
      <>
        <NotInstrumented targets={tg} />
        {canRead && items.length > 0 && (
          <>
            <ProfileView detail={detail.data} pending={!!current && detail.isPending} failed={!!current && detail.isError} />
            <ProfileHistory items={items} current={current} onPick={setPicked} failed={list.isError} />
          </>
        )}
      </>
    );
  }
  return (
    <>
      <AiLine
        className="c12"
        action={
          can("cluster.operate") ? (
            <Btn small onClick={() => setCapturing(true)}>
              {p.capture}
            </Btn>
          ) : (
            <LockedAction need="cluster.operate">{p.capture}</LockedAction>
          )
        }
      >
        {!canRead ? (
          <span>{fill(p.lockedLine, { lock: lockText.title })}</span>
        ) : list.isError ? (
          <span>{t.ui.states.loadFailed}</span>
        ) : items.length > 0 ? (
          <b>{noteText(items.find((x) => x.id === current) ?? items[0])}</b>
        ) : list.isPending ? null : (
          <span>{p.noneYet}</span>
        )}
      </AiLine>
      {!canRead ? (
        <Card className="c12">
          <CardBody>
            <Locked need="profiles.read" />
          </CardBody>
        </Card>
      ) : (
        <ProfileView
          detail={detail.data}
          pending={!!current && detail.isPending}
          failed={!!current && detail.isError}
        />
      )}
      {canRead && (
        <ProfileHistory items={items} current={current} onPick={setPicked} failed={list.isError} />
      )}
      {capturing && (
        <ProfileCaptureModal
          targets={tg}
          namespace={namespace}
          service={service}
          env={env}
          onClose={() => setCapturing(false)}
          onDone={(id) => setPicked(id)}
        />
      )}
    </>
  );
}

function NotInstrumented({ targets }: { targets: ProfileTargets }) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  return (
    <Card title={p.notInstrumented} className="c12">
      <CardBody>
        <Note>{p.reasons[targets.reason] ?? targets.reason}</Note>
        <p className="sm mut">{fill(p.howTo, { port: targets.portName })}</p>
      </CardBody>
    </Card>
  );
}
