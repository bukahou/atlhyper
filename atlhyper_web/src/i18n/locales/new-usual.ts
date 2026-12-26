/**
 * 事件页「就当新的平时」一栏：能不能认、认了会怎样、谁认的、怎么撤回。判断与数由后端给，这里只有说法
 */
export const newUsualZh = {
  /** 事件列表：这样结束的，状态写什么；恢复用时的平均里没算它们 */
  inList: { state: "当作新的平时", mttr: "就当新的平时的 {n} 起没算（没有恢复）" },
  waiting: "{at} 还没回到原来的水平时，可以就当新的平时",
  available: "已经 {d} 没回到原来的水平：{levels}",
  blocked: "一直没回到原来的水平，但这起事件里还有别的问题没好（{names}），现在不能就当新的平时",
  accept: "就当新的平时",
  accepted: "{who} 在 {at} 把这个水平就当新的平时：{levels}。比它还差很多时会再报；{until} 之后自己失效",
  undo: "撤回",
  was: "{who} 在 {at} 把这个水平就当过新的平时：{levels}。",
  ended: {
    returned: "{at} 回到了原来的水平，已经不算数",
    expired: "{at} 满 7 天，已经自己失效",
    undone: "{who} 在 {at} 撤回了",
  } as Record<string, string>,
  someone: "有人",
  sep: "，",
  confirm: {
    title: "就当新的平时",
    items: "认下的是现在变差的这几项：",
    rules: "这起事件就此结束，不写成已恢复，会通知一次。以后停在这个水平不再报，比它还差很多时照样报；自己回到原来的水平之后，再变差按原来的平时算。点错了可以在这一页撤回。",
    root: "它归在「{root}」下面：只认这一起，源头那一起不受影响。",
    impacted: "归在它下面的 {n} 起不会跟着结束，还没好的会各自提醒。",
    group: "与它同一组的另外 {n} 起要各自认。",
  },
  done: "已就当新的平时",
  undone: "已撤回，照原来的平时重新判",
  changed: "事件已经不是刚才的样子，页面已刷新，请再看一眼",
  failed: "没有存下来，请再试一次",
};

export type NewUsualTranslations = typeof newUsualZh;

export const newUsualJa: NewUsualTranslations = {
  inList: { state: "新しい普段として登録", mttr: "新しい普段として登録した {n} 件は含めません（復旧ではありません）" },
  waiting: "{at} になっても元の水準に戻らない場合は、新しい普段として登録できます",
  available: "{d}たっても元の水準に戻っていません：{levels}",
  blocked: "元の水準に戻っていませんが、このインシデントには未解決の別の問題（{names}）があるため、まだ新しい普段として登録できません",
  accept: "新しい普段として登録",
  accepted: "{who} さんが {at} にこの水準を新しい普段として登録しました：{levels}。これより大きく悪化したら再度検知します。{until} に自動で無効になります",
  undo: "取り消す",
  was: "{who} さんが {at} にこの水準を新しい普段として登録しました：{levels}。",
  ended: {
    returned: "{at} に元の水準へ戻ったため、すでに無効です",
    expired: "{at} に 7 日が過ぎ、自動で無効になりました",
    undone: "{who} さんが {at} に取り消しました",
  },
  someone: "担当者",
  sep: "、",
  confirm: {
    title: "新しい普段として登録",
    items: "現在悪化している次の項目を登録します：",
    rules: "このインシデントは終了しますが、復旧とは記録されず、通知が 1 回届きます。以後、この水準のままなら検知せず、これより大きく悪化したら検知します。元の水準に戻った後に再び悪化した場合は、元の普段と比べて判断します。間違えた場合はこのページで取り消せます。",
    root: "「{root}」の影響を受けたインシデントです。登録するのはこの 1 件だけで、原因側のインシデントは変わりません。",
    impacted: "この影響を受けた {n} 件は一緒に終了しません。未解決のものは個別に通知されます。",
    group: "同じグループのほかの {n} 件は、それぞれ登録が必要です。",
  },
  done: "新しい普段として登録しました",
  undone: "取り消しました。元の普段と比べて判断し直します",
  changed: "インシデントの状態が変わったため、ページを更新しました。もう一度ご確認ください",
  failed: "保存できませんでした。もう一度お試しください",
};

export const newUsualEn: NewUsualTranslations = {
  inList: { state: "Accepted as the new usual", mttr: "{n} accepted as the new usual not counted (never recovered)" },
  waiting: "If it is still not back to where it was at {at}, you can treat this level as the new usual",
  available: "Not back to where it was after {d}: {levels}",
  blocked: "Not back to where it was, but this incident still has other problems ({names}), so it can’t be treated as the new usual yet",
  accept: "Treat as the new usual",
  accepted: "{who} accepted this level as the new usual at {at}: {levels}. You will hear again if it gets much worse. This expires on {until}",
  undo: "Undo",
  was: "{who} accepted this level as the new usual at {at}: {levels}. ",
  ended: {
    returned: "It went back to where it was at {at}, so this no longer applies",
    expired: "It expired at {at}, after 7 days",
    undone: "{who} undid it at {at}",
  },
  someone: "Someone",
  sep: ", ",
  confirm: {
    title: "Treat as the new usual",
    items: "This accepts everything that is worse right now:",
    rules: "The incident closes now. It is not marked as recovered, and one notification goes out. Staying at this level no longer opens an incident, but getting much worse still does. Once it goes back to where it was, the old usual applies again. If this was a mistake, undo it on this page.",
    root: "This incident is affected by “{root}”. Only this one is accepted; the source incident does not change.",
    impacted: "The {n} {n|incident|incidents} affected by this one will not close with it. Any that are still open will notify on their own.",
    group: "The other {n} {n|incident|incidents} in this group must be accepted separately.",
  },
  done: "Accepted as the new usual",
  undone: "Undone. It is judged against the old usual again",
  changed: "The incident has changed, so the page was refreshed. Please check again",
  failed: "It was not saved. Please try again",
};
