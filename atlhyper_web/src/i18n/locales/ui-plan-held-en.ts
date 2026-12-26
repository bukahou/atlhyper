/** 白名单里的方案没有自动执行的原因（后端给的码，事件时间线与审计按它写） */
export const planHeldEn: Record<string, string> = {
  quota_used: "One report can run at most one plan on its own, and another plan took that slot. This one waits for approval.",
  before_recovery: "The investigation it is based on is from before the incident recovered; the plan was created after it came back. It waits for approval.",
  hpa_managed: "An HPA manages the object and would undo the replica count. It waits for approval.",
  argo_managed: "Argo CD manages the object with auto-sync or self-heal and would undo the change. It waits for approval.",
  target_busy: "Another plan is running or being watched on the same object. It waits for approval.",
  target_missing: "The latest snapshot doesn’t have the object or container. It waits for approval.",
  target_replaced: "The object was deleted and recreated, so it isn’t the one the plan was made for. It waits for approval.",
  superseded: "A newer investigation replaced the one it came from. The plan expired.",
  expired: "The incident closed. The plan expired.",
  plan_state: "Someone just approved the plan, or it expired.",
  error: "Checking or saving failed. It waits for approval.",
  system_namespace: "The object is in a system namespace or in AtlHyper’s own namespace, where nothing is changed without approval. It waits for approval.",
  scale_to_zero: "It would scale the object to 0 replicas, which never happens without approval. It waits for approval.",
  unrelated_target: "By AtlHyper’s own records, the object has nothing to do with the incident it investigated: it isn’t the subject, a member or an affected object, and isn’t on its dependency path. It waits for approval.",
};
