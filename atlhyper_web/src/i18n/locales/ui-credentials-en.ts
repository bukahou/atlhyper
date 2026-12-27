/** 凭据的英文文案。形状与 ui-credentials-zh.ts 相同 */
import type { credentialsZh } from "./ui-credentials-zh";

export const credentialsEn: typeof credentialsZh = {
  own: {
    content: "This holds AtlHyper’s own credentials, used for sign-in, encryption and cluster connections. Nobody can see the contents here, administrators included. Read it from the cluster if you need it.",
    env: "AtlHyper’s own credential, shown to nobody",
  },
};
