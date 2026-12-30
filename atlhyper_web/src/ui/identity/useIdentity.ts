"use client";

import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { serviceDirectoryQuery } from "@/queries/service-directory";
import { identityLookup, type IdentityLookup } from "./directory";

/** 查一个服务的身份；清单没取到时都写完整的名字 */
export function useIdentity(): IdentityLookup {
  const { clusterId } = useCurrentCluster();
  const { data } = useQuery(serviceDirectoryQuery(clusterId));
  return useMemo(() => identityLookup(data), [data]);
}
