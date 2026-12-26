import type { releaseAfterZh, releaseCodesZh } from "./ui-release-after-zh";

/** Whether a release made things worse; shared by the overview, changes and services pages */
export const releaseAfterEn: typeof releaseAfterZh = {
  services: "{n} {n|service|services}",
  some: "{n}: {text}",
  named: "{names}: {text}",
  namedMore: "{names} and others ({n} in total): {text}",
  justNow: "just released, still watching",
  plain: {
    watching: "released {n} min ago, still watching",
    fine_so_far: "no worse in the first {n} min",
    fine: "no worse since",
    replaced: "replaced by another release after {n} min, too soon to tell",
    few_samples: "too few requests to tell",
    no_requests: "no requests since",
    no_baseline: "usual levels not known yet, nothing to compare with",
    unread: "couldn’t check how it went",
  },
  worse: {
    still_worse: { errors: "failing more", slower: "slower" },
    recovered: { errors: "failed more for a while, fine now", slower: "slower for a while, fine now" },
    unclear: { errors: "failed more, too few requests now to tell if it’s over", slower: "got slower, too few requests now to tell if it’s over" },
    replaced_worse: { errors: "failed more, then replaced by another release", slower: "got slower, then replaced by another release" },
    already_worse: { errors: "already failing before the release, no worse since", slower: "already slow before the release, no worse since" },
    already_recovered: { errors: "already failing before the release, fine since", slower: "already slow before the release, fine since" },
  },
  row: {
    lead: "Since the {at} release: {what}",
    slower: "slower, {metric} {before} → {after}",
    slowerUsual: "slower, {metric} {after}, usually {usual} at most",
    errors: "more errors, error rate {before} → {after}",
    errorsUsual: "more errors, error rate {after}, usually {usual} at most",
  },
};

export const releaseCodesEn: typeof releaseCodesZh = {
  "watch.release_slower": "Slower since the {at} release: {metric} went from {beforeMs} to {afterMs}, not enough to alert",
  "watch.release_slower_usual": "Slower since the {at} release: P99 reached {afterMs}, usually {usualMs} at most, not enough to alert",
  "watch.release_errors": "More errors since the {at} release: the error rate reached {afterPct}%, usually {usualPct}% at most, not enough to alert",
  "brief.scope_but": "{services} {services|service|services}, {hosts} public {hosts|domain|domains} and {nodes} {nodes|node|nodes} look as usual, except for the following.",
  "brief.release_slower": "{name} got slower after a release, see below.",
  "brief.release_errors": "{name} has had more errors since a release, see below.",
  "brief.release_worse": "{name} and others got worse after a release ({count} {count|service|services}), see below.",
  "brief.unsure": "{count} {count|service is|services are} still learning {count|its|their} usual levels, so it’s too early to tell.",
  "services.ok_some": "{ok} {ok|service is|services are} fine.",
  "services.unsure": "{count} {count|is|are} still learning {count|its|their} usual levels, so it’s too early to tell.",
  "service.release_slower": "Slower since the {at} release: {metric} went from {beforeMs} to {afterMs} (compared with the {minutes} minutes before it).",
  "service.release_slower_usual": "Slower since the {at} release: P99 reached {afterMs}, against a usual maximum of {usualMs}.",
  "service.release_errors": "More errors since the {at} release: the error rate reached {afterPct}%, against a usual maximum of {usualPct}%.",
  "service.release_recovered": "It got worse after the {at} release and has since recovered.",
  "service.release_unclear": "It got worse after the {at} release. There are too few requests now to tell whether it has recovered.",
  "service.release_watching": "Released at {at}, {minutes} {minutes|minute|minutes} ago. Still watching whether it got worse.",
  "service.release_already": "It was already worse than usual before the {at} release and hasn’t got worse since, so that release isn’t the cause.",
  "service.release_fixed": "It was already worse than usual before the {at} release and has been fine since.",
  "service.release_unread": "Couldn’t check whether the latest release made things worse.",
  "map.release_worse": "{count} {count|service|services} got worse after a release and {count|hasn’t|haven’t} recovered. Start with {first}.",
};
