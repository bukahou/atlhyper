"use client";

/**
 * 登进那台机器之后要跑的一条命令，与「收到了没有」。令牌只在调用方手里，关掉就没有了。
 * 地址默认是配置里写着的对外地址，没有就是打开网页用的这个；改过之后命令跟着变。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { MachineIssued } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { installCommand, readMasterAddress, REMOVE_COMMAND } from "@/lib/machine-command";
import { machineQuery, machinesQuery } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { Modal } from "@/ui/overlays/Modal";
import { paths } from "@/lib/paths";
import { Btn, Spinner } from "@/ui/primitives/basic";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Field, Note } from "@/ui/primitives/layout";

/** 装在机器上的程序实际占多少、下载多大（MB） */
const TAKES = { memory: 25, disk: 100, download: 29 };

export interface Issued extends MachineIssued {
  clusterId: string;
}

export function InstallModal({ issued, onClose }: { issued: Issued; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.machines.install;
  const { machine, token } = issued;
  const name = machine.name;
  const configured = useQuery(machinesQuery(issued.clusterId)).data?.publicUrl;
  const [typed, setTyped] = useState<string | null>(null);
  const text = typed ?? (configured || window.location.origin);
  const address = readMasterAddress(text);
  // 换令牌时原来就有数据：看这枚令牌之后有没有新的到
  const now = useQuery(machineQuery(machine.id)).data?.machine;
  const arrived = now?.lastSeenAt && Date.parse(now.lastSeenAt) > Date.parse(machine.tokenIssuedAt || "1970-01-01T00:00:00Z") ? now : null;

  return (
    <Modal
      sticky
      wide
      title={fill(s.title, { name })}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>{t.ui.common.close}</Btn>
          <Btn variant="primary" href={paths.machine(name)} onClick={onClose}>{s.open}</Btn>
        </>
      }
    >
      <Field label={s.address} hint={address.problem === "invalid" ? undefined : typed === null && configured ? s.addressSet : s.addressOpened}>
        <input className="input mono" value={text} spellCheck={false} onChange={(e) => setTyped(e.target.value)} />
      </Field>
      {address.problem === "invalid" && <Note tone="crit">{s.addressInvalid}</Note>}
      {address.problem === "own_computer" && <Note tone="crit">{fill(s.ownComputer, { address: address.url })}</Note>}
      {address.plain && address.problem === null && <Note tone="warn">{s.plain}</Note>}
      <p className="sm">{fill(s.run, { name })}</p>
      {address.url !== "" && <CopyLine text={installCommand(address.url, token)} failed={s.copyFailed} />}
      <div role="status">
        {arrived ? (
          <Note tone="acc" icon="check">{arrived.cpuCores > 0 ? fill(s.received, { os: arrived.os || "Linux", cores: arrived.cpuCores, memory: formatBytes(arrived.memoryBytes, 0) }) : s.receivedFirst}</Note>
        ) : (
          <p className="row sm mut">
            <Spinner />
            <span>{fill(machine.lastSeenAt ? s.waitingAgain : s.waiting, { name })}</span>
          </p>
        )}
      </div>
      <p className="sm mut">{fill(s.what, TAKES)}</p>
      <p className="sm mut">{s.remove}</p>
      <CopyLine text={REMOVE_COMMAND} failed={s.copyFailed} />
    </Modal>
  );
}
