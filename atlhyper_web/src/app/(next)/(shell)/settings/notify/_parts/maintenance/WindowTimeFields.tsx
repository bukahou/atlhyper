"use client";

/** 表单里「什么时候、多长」：每周的选星期几、几点、时区；一次性的选哪天几点（看的人的时间）。时长两种共用，可以直接填，也可以点常用值 */
import type { MaintenanceLimits } from "@/api/maintenance";
import { useI18n } from "@/i18n/context";
import { dayText, WEEK } from "@/lib/maintenance/window-text";
import { durationChoices, timeZoneChoices, toggleWeekday, type MaintenanceDraft } from "@/lib/maintenance/window-form";
import { knowsTimeZone } from "@/lib/maintenance/zoned-time";
import { fill } from "@/lib/format/template";
import { deviceTimeZone } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { durationLabel } from "@/lib/incident/format";
import { Chip } from "@/ui/primitives/basic";
import { FormGroup } from "./FormGroup";

interface Props {
  draft: MaintenanceDraft;
  limits: MaintenanceLimits;
  /** 填得不对的，写在那一项下面 */
  errors: Partial<Record<"weekdays" | "startTime" | "startsAt" | "duration", string>>;
  onChange: (change: Partial<MaintenanceDraft>) => void;
}

export function WindowTimeFields({ draft, limits, errors, onChange }: Props) {
  const { t } = useI18n();
  const m = t.ui.maintenance;
  const f = m.form;
  const now = useNow(15_000);
  const device = deviceTimeZone();
  const weekly = draft.kind === "weekly";
  return (
    <>
      {weekly && (
        <FormGroup label={f.weekdays} error={errors.weekdays}>
          <div className="mw-days">
            {WEEK.map((day) => {
              const on = draft.weekdays.includes(day);
              return <button key={day} type="button" className={on ? "on" : undefined} aria-pressed={on} onClick={() => onChange({ weekdays: toggleWeekday(draft.weekdays, day) })}>{m.weekday.paren[day]}</button>;
            })}
          </div>
        </FormGroup>
      )}
      <div className="pform">
        {weekly ? (
          <FormGroup label={f.startTime} error={errors.startTime}>
            <input className="input" type="time" aria-label={f.startTime} value={draft.startTime} onChange={(e) => onChange({ startTime: e.target.value })} />
          </FormGroup>
        ) : (
          <FormGroup label={f.startsAt} error={errors.startsAt} hint={fill(f.localTime, { zone: device })}>
            <input className="input" type="datetime-local" aria-label={f.startsAt} value={draft.startsAtLocal} onChange={(e) => onChange({ startsAtLocal: e.target.value })} />
          </FormGroup>
        )}
        <FormGroup label={f.duration} error={errors.duration}>
          <input className="input" type="number" min={1} max={limits.maxDurationMinutes} step={1} inputMode="numeric" aria-label={f.duration} value={draft.durationMinutes} onChange={(e) => onChange({ durationMinutes: e.target.value })} />
        </FormGroup>
      </div>
      <div className="mw-quick">
        <div className="chips">
          {durationChoices(limits).map((minutes) => (
            <Chip key={minutes} on={draft.durationMinutes === String(minutes)} onClick={() => onChange({ durationMinutes: String(minutes) })}>
              {durationLabel(minutes * 60, t.ui.incidents.duration)}
            </Chip>
          ))}
        </div>
        <small>{f.durationHint}</small>
      </div>
      {weekly && (
        <FormGroup label={f.timeZone} hint={knowsTimeZone(draft.timeZone) ? fill(f.timeZoneNow, { now: dayText(now, draft.timeZone, now, m) }) : undefined}>
          <select className="input" aria-label={f.timeZone} value={draft.timeZone} onChange={(e) => onChange({ timeZone: e.target.value })}>
            {timeZoneChoices(device, draft.timeZone).map((zone) => <option key={zone} value={zone}>{zone}</option>)}
          </select>
        </FormGroup>
      )}
    </>
  );
}
