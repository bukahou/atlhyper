/**
 * 计划内的中断的英文文案。形状与 ui-expected-zh.ts 相同。
 * {cause} 是原因（the release of checkout / the maintenance window “Weekly reboot”），由 cause 与名字拼出，放在句子中间，所以小写开头。
 */
import type { expectedZh } from "./ui-expected-zh";

export const expectedEn: typeof expectedZh = {
  tag: "Planned",
  cause: { rollout: "the release of {label}", window: "the maintenance window “{label}”", cordon: "maintenance on node {label}" },
  causeUnnamed: { rollout: "a release", window: "a maintenance window", cordon: "node maintenance" },
  list: {
    title: "Planned downtime",
    count: "Planned downtime: {n}",
    round: {
      liveOne: "Down now: {cause}, since {at}",
      live: "Down now: {cause}, since {at}, {total} {total|incident|incidents}",
      pastOne: "Last time: {cause}, down for {d} from {at}",
      past: "Last time: {cause}, from {at}, {total} {total|incident|incidents}, each down for {d}",
      pastOneUnknown: "Last time: {cause}, from {at}",
      pastUnknown: "Last time: {cause}, from {at}, {total} {total|incident|incidents}",
      span: "{a} to {b}",
      joiner: ", ",
      states: { ongoing: "{n} still down", recovered: "{n} recovered", clearing: "{n} cleared, confirming", lost: "{n} closed after losing contact, recovery unknown", overdue: "{n} became {n|a normal incident|normal incidents}" },
      stateOne: { recovered: "recovered", clearing: "cleared, confirming", lost: "closed after losing contact, recovery unknown", overdue: "became a normal incident" },
      stateAll: { recovered: "all recovered", clearing: "all cleared, confirming", lost: "all closed after losing contact, recovery unknown", overdue: "all became normal incidents" },
    },
    hint: "Known in advance, so not a fault: no notifications, no automatic investigation, and not counted above",
    open: "Show planned only",
    back: "Back to all incidents",
    sorted: "Sorted by last activity",
    empty: "No planned downtime",
  },
  notCounted: "excluding {n} planned",
  notice: {
    active: {
      rollout: "Planned downtime: {cause} is in progress. This kind of release stops the old version before it starts the new one, so a gap is expected.",
      window: "Planned downtime: {cause} is active, so problems now are expected.",
      cordon: "Planned downtime: {cause} is in progress. The node was cordoned before it went down, so this isn’t treated as a fault.",
    },
    activeRule: "No notifications and no automatic investigation. If it hasn’t recovered by {until}, it becomes a normal incident, with notifications and investigation as usual.",
    past: {
      rollout: "Planned downtime: {cause} stopped the old version before it started the new one, so a gap was expected. {now}",
      window: "Planned downtime: it happened during {cause}. {now}",
      cordon: "Planned downtime: the node was cordoned before it went down ({cause}). {now}",
    },
    clearing: "It has cleared; confirming.",
    clearingRule: "No notifications and no automatic investigation. It closes once recovery is confirmed. If it goes down again before that and it isn’t planned, it becomes a normal incident.",
    clearingWindowRule: "No notifications and no automatic investigation. Once recovery is confirmed, it closes when the window ends ({until}).",
    recovered: "It has recovered.",
    lost: "It closed after losing contact, so recovery is unknown.",
    endedRule: "No notifications were sent, it wasn’t investigated automatically, and it doesn’t count in incident statistics.",
    overdue: "Counted as planned downtime at first ({cause}). It became a normal incident at {at}: {why}.",
    overdueNoReason: "Counted as planned downtime at first ({cause}). It became a normal incident at {at}.",
    overdueRule: "Since then it is notified, investigated and counted as usual. Its ID, start time and timeline are kept.",
  },
  viewWindow: "View this window",
  overdueReason: {
    rollout_failed: "the release failed",
    still_down: "still down after the release finished",
    deadline: "the release passed its deadline without finishing",
    not_covered: "it went down again after recovery, and that wasn’t planned",
    other_signal: "the same object had another problem",
    cannot_tell: "no data at the deadline, so recovery couldn’t be confirmed",
    window_ended: "still down when the maintenance window ended",
    node_not_back: "the node wasn’t back 15 minutes after it went down",
  },
  timeline: {
    overdue: "Planned downtime became a normal incident ({cause}): {why}",
    overdueNoReason: "Planned downtime became a normal incident ({cause})",
    recovered: "Recovery confirmed",
    closed: "Incident closed (planned downtime has no observation period: it closes once recovery is confirmed, or when its maintenance window ends)",
  },
  postmortemNotReady: "Planned downtime doesn’t need a postmortem. You can still draft one after recovery.",
};
