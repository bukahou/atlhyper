"use client";

/**
 * 问的内容：哪个程序（主机名最显眼，自称的名字写明没核实过）、用的是哪个账号、它能看什么、不能做什么、允许之后回到哪里；
 * 只有刚刚是自己发起的才点允许（别人能把他那边发起的连接地址发过来）。
 * 停太久、换了账号时后端要求重新看一遍：重新取一次，再问
 */
import { useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { connectFailure, type ConnectFailure } from "@/lib/login/connect-failure";
import { leaveTo } from "@/lib/login/leave-page";
import { decideConnectionMutation, type ConnectPrompt } from "@/queries/programs";
import { useAuthStore } from "@/store/authStore";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";

interface Props {
  prompt: ConnectPrompt;
  request: string;
  /** 为什么又问了一遍；第一次问时为 null */
  notice: ConnectFailure | null;
  askAgain: (why: ConnectFailure) => void;
}

export function ConnectPromptCard({ prompt, request, notice, askAgain }: Props) {
  const { t } = useI18n();
  const c = t.ui.programs.connect;
  const router = useRouter();
  const logout = useAuthStore((s) => s.logout);
  const names = t.ui.levels.names as Record<number, string>;
  const decide = useMutation(decideConnectionMutation());
  const [failure, setFailure] = useState<ConnectFailure | "switchFailed" | null>(null);
  const [leaving, setLeaving] = useState(false);

  const press = (allow: boolean) => {
    setFailure(null);
    decide.mutate(
      { allow, decision: { ticket: prompt.ticket, accountId: prompt.account.id }, leave: (address) => (leaveTo(address) ? setLeaving(true) : setFailure("unknown")) },
      {
        onError: (error) => {
          const why = connectFailure(error);
          if (why === "signedOut") return router.replace(paths.login(paths.connect(request)));
          if (why !== "stale" && why !== "accountChanged") return setFailure(why);
          askAgain(why);
        },
      },
    );
  };
  const switchAccount = () => logout().then(() => router.replace(paths.login(paths.connect(request))), () => setFailure("switchFailed"));
  const said = failure ?? notice;
  const over = failure === "expired" || failure === "off" || failure === "invalid" || failure === "kept";

  return (
    <>
      <h1><span className="asker">{prompt.program.host}</span> {c.title}</h1>
      {prompt.program.claimedName && <p className="sm mut2">{fill(t.ui.programs.claimed, { name: prompt.program.claimedName })}</p>}
      {said && <Note tone="warn" icon="alert">{said === "switchFailed" ? c.switchFailed : c.failures[said]}</Note>}
      <dl>
        <dt>{c.account}</dt>
        <dd className="row wrap">
          <span className="grow"><b>{prompt.account.name}</b> <span className="mut2">{`${prompt.account.level} · ${names[prompt.account.level]}`}</span></span>
          <Btn small onClick={() => void switchAccount()}>{c.switchAccount}</Btn>
        </dd>
        <dt>{c.canSee}</dt>
        <dd>
          <ul>{prompt.canSee.map((kind) => <li key={kind}>{c.kinds[kind]}</li>)}</ul>
          <small>{c.levelNote}</small>
        </dd>
        <dt>{c.cannot}</dt>
        <dd>{c.cannotBody}</dd>
        {!prompt.returnsToThisComputer && (
          <>
            <dt>{c.returns}</dt>
            <dd className="mono">{prompt.returnsTo}</dd>
          </>
        )}
      </dl>
      {prompt.returnsToThisComputer && <p className="sm mut">{fill(c.thisComputer, { host: prompt.returnsTo })}</p>}
      <Note tone="warn" icon="alert">{c.onlyIfYou}</Note>
      {leaving ? (
        <p className="mut">{fill(c.leaving, { host: prompt.returnsTo })}</p>
      ) : (
        <span className="row answers">
          <Btn variant="primary" disabled={decide.isPending || over} onClick={() => press(true)}>{decide.isPending ? t.ui.common.working : c.allow}</Btn>
          <Btn disabled={decide.isPending || over} onClick={() => press(false)}>{c.deny}</Btn>
        </span>
      )}
      <p className="xs mut2">{c.undo}</p>
    </>
  );
}
