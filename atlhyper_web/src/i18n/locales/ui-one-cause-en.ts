import type { oneCauseZh } from "./ui-one-cause-zh";

/** Several problems from one cause; {shared} is what they have in common */
export const oneCauseEn: typeof oneCauseZh = {
  together: {
    title: "Broke within the same minute",
    head: "This incident carries the investigation: {n} unrelated {n|incident|incidents} started within the same minute. They probably share one cause, but its source isn’t known yet. Only this one is investigated and gets a postmortem draft automatically.",
    headShared: "This incident carries the investigation: {n} unrelated {n|incident|incidents} started within the same minute. They probably share one cause, but its source isn’t known yet; they {shared}. Only this one is investigated and gets a postmortem draft automatically.",
    headUnlike: "This incident carries the investigation: {n} unrelated {n|incident|incidents} started within the same minute. Their problems differ, so it could be one cause or coincidence, and the source isn’t known yet. Only this one is investigated and gets a postmortem draft automatically.",
    headUnlikeShared: "This incident carries the investigation: {n} unrelated {n|incident|incidents} started within the same minute. Their problems differ, so it could be one cause or coincidence, and the source isn’t known yet; they {shared}. Only this one is investigated and gets a postmortem draft automatically.",
    member: "This incident and {others} {others|other|others} broke within the same minute. See the lead incident for the investigation and postmortem: ",
    aside: "Three or more unrelated problems that started within {window} of each other are merged into one. Objects that had just been released, that have a clear reason of their own (out of memory, image can’t be pulled, bad configuration), or that break often, don’t count.",
    postmortem: "This incident is merged with others that broke within the same minute. Only the lead incident’s postmortem is drafted automatically: ",
  },
  entry: {
    title: "Caused by one component going down",
    head: "This incident carries the investigation: traffic from outside passes through this component, and {others} public {others|domain|domains} stopped opening when it went down. Only this one is investigated and gets a postmortem draft automatically.",
    member: "{shared}, which traffic from outside passes through, went down and caused this incident ({n} in all). See that component’s incident for the investigation and postmortem: ",
    aside: "Merged when a declared entry component, or the gateway the routes attach to, goes down and two or more domains behind it stop opening at the same time",
    postmortem: "This incident was caused by an entry component going down. Only that component’s postmortem is drafted automatically: ",
  },
  dependency: {
    title: "Caused by one shared dependency",
    head: "This incident carries the investigation: {n} {n|incident|incidents} started at the same moment. They {shared}, and the extra time or failures are all there. Only this one is investigated and gets a postmortem draft automatically.",
    member: "This incident and {others} {others|other|others} started at the same moment. They {shared}, and the extra time or failures are all there. See the lead incident for the investigation and postmortem: ",
    aside: "Merged when the same database or address outside the cluster slows several callers down or makes them fail at the same moment. It has no detection of its own; this is judged from what its callers recorded.",
    postmortem: "This incident is merged with others hit by the same dependency. Only the lead incident’s postmortem is drafted automatically: ",
  },
};
