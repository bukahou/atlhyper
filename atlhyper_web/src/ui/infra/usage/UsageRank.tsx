"use client";

/** 一样东西的排行：前五个，其余的点开看，「其他」一直在最后。行数不跟着指着的那一刻变，下面的图不会跟着跳 */
import { useState } from "react";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Tile } from "../Tile";
import { amount, ranking, rowName, type RankLine, type Spot, type UsageList } from "./usage-view";

const FIRST = 5;

export function UsageRank({ title, aside, list, spot }: { title: string; aside?: React.ReactNode; list: UsageList; spot: Spot }) {
  const { t } = useI18n();
  const [all, setAll] = useState(false);
  const { lines, other } = ranking(list, spot);
  const listed = list.rows.filter((r) => r.kind !== "other").length;
  const folds = listed > FIRST + 1;
  const slots = folds && !all ? FIRST : listed;
  const most = Math.max(...lines.map((x) => x.value), other?.value ?? 0);
  const line = (x: RankLine | null, key: string) => <RankRow key={key} list={list} line={x} most={most} />;
  return (
    <Tile className="use-rank" title={title} aside={aside}>
      <ol>
        {Array.from({ length: slots }, (_, i) => line(lines[i] ?? null, String(i)))}
        {folds && (
          <li className="use-more">
            <button type="button" className="more-rows" aria-expanded={all} onClick={() => setAll((v) => !v)}>
              {all ? t.ui.states.fewerRows : fill(t.ui.states.moreRows, { n: listed - FIRST })}
            </button>
          </li>
        )}
        {line(other, "other")}
      </ol>
    </Tile>
  );
}

function RankRow({ list, line, most }: { list: UsageList; line: RankLine | null; most: number }) {
  const { t } = useI18n();
  if (!line) return <li className="none" aria-hidden="true">&nbsp;</li>;
  const { name, note } = rowName(line.row, t.ui.whoUses);
  return (
    <li className={`hue${line.row.color}`}>
      <span><i /><b>{name}</b>{note && <small>{note}</small>}</span>
      <em>{amount(list.resource, line.value)}</em>
      <u style={{ width: `${(line.value / most) * 100}%` }} />
    </li>
  );
}
