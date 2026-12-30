"use client";

/**
 * 「看哪个环境」：外壳里那一排与每一页用的是同一个。页面用 useEnvGroup（登记自己跟着它走），外壳用 useEnvChoice（只读与改）。
 */
import { useEffect, useSyncExternalStore } from "react";
import { useSearchParams } from "next/navigation";
import { create } from "zustand";
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { createLocalPreferenceStore } from "@/lib/local-preference-store";
import { serviceDirectoryQuery } from "@/queries/service-directory";
import { chosenEnv, parseRemembered } from "@/ui/shell/env-choice";
import { useEnvInUse } from "@/ui/shell/range-use";

const rememberedStore = createLocalPreferenceStore<string>({ storageKey: "atlhyper-ui-env", parse: (raw) => raw ?? "{}", serverValue: "{}" });

/**
 * 从带着环境的链接打开的（env：链接里的环境名）：到别的页还按它，点过那一排之后就不再管；
 * dismissed 是点的时候的地址参数，还停在那个地址上时不再读它
 */
const linkedStore = create<{ env: string | null; dismissed: string | null }>(() => ({ env: null, dismissed: null }));

export function useEnvChoice(inUrl: string | null = null) {
  const { clusterId } = useCurrentCluster();
  const directory = useQuery(serviceDirectoryQuery(clusterId));
  const remembered = parseRemembered(useSyncExternalStore(rememberedStore.subscribe, rememberedStore.getSnapshot, rememberedStore.getServerSnapshot));
  const stored = linkedStore((s) => s.env);
  const linked = inUrl ?? stored;
  const choose = (group: string) => {
    linkedStore.setState({ env: null, dismissed: new URLSearchParams(window.location.search).toString() });
    rememberedStore.set(JSON.stringify({ ...remembered, [clusterId]: group }));
  };
  // 清单没取到时不筛：分不出环境总比把数据藏起来好。失败过一次就这样定下来，之后每次重取时不退回「还不知道」（那样整页会跟着空一下）
  const group = directory.data ? chosenEnv(directory.data, remembered[clusterId], linked) : directory.errorUpdateCount > 0 ? "" : null;
  return { environments: directory.data?.environments ?? [], production: directory.data?.production ?? "", group, choose, directory };
}

/** 这一页看哪一组环境：空串 = 全部；null = 还不知道（清单在取，先不要发请求） */
export function useEnvGroup(): string | null {
  useEnvInUse();
  const params = useSearchParams();
  const url = params.toString();
  const env = params.get("env");
  const dismissed = linkedStore((s) => s.dismissed);
  const inUrl = dismissed === url ? null : env;
  // 链接里的当场就用（先按记着的发一次请求再换，会多查一遍、闪一下），并留给顶栏与之后的页
  useEffect(() => {
    if (inUrl !== null) linkedStore.setState({ env: inUrl });
  }, [inUrl]);
  return useEnvChoice(inUrl).group;
}
