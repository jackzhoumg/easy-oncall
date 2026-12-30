import { useLocale } from "@/lib/i18n";
import { formatShanghai, formatShanghaiClock } from "@/lib/time";

/** 时间轴上的一段值班。override 表示临时覆盖，ended 表示覆盖已结束、只读。 */
export type TimelineSlot = {
  user: string;
  start: string;
  end: string;
  override?: boolean;
  ended?: boolean;
};

/** 周视图入参。days 为上海日期；onSelect 有值且段未结束时，整段可点去做覆盖。 */
type WeekTimelineProps = {
  days: string[];
  slots: TimelineSlot[];
  onSelect?: (slot: TimelineSlot) => void;
};

/** 上海时区某一天的起止毫秒。日界按 +08:00，和排班页其它时间计算保持一致。 */
function dayBounds(day: string) {
  const start = new Date(`${day}T00:00:00+08:00`).getTime();
  return { start, end: start + 24 * 60 * 60 * 1000 };
}

/** 一段值班只要和这一天有交集，就会出现在这一列。跨午夜的段会同时出现在两天。 */
function slotOverlapsDay(slot: TimelineSlot, day: string) {
  const bounds = dayBounds(day);
  const start = new Date(slot.start).getTime();
  const end = new Date(slot.end).getTime();
  return start < bounds.end && end > bounds.start;
}

/** 甘特图把跨日但连续的同一人、同一覆盖状态合成一条，避免一天一段把交接看碎。 */
function mergeAdjacentSlots(slots: TimelineSlot[]) {
  const merged: TimelineSlot[] = [];
  for (const slot of slots) {
    const previous = merged[merged.length - 1];
    if (
      previous &&
      previous.user === slot.user &&
      Boolean(previous.override) === Boolean(slot.override) &&
      Boolean(previous.ended) === Boolean(slot.ended) &&
      previous.end === slot.start
    ) {
      previous.end = slot.end;
      continue;
    }
    merged.push({ ...slot });
  }
  return merged;
}

function windowBounds(days: string[]) {
  if (days.length === 0) return { start: 0, end: 1 };
  const start = dayBounds(days[0]).start;
  const end = dayBounds(days[days.length - 1]).end;
  return { start, end };
}

function slotStyle(slot: TimelineSlot, days: string[]) {
  const window = windowBounds(days);
  const start = Math.max(new Date(slot.start).getTime(), window.start);
  const end = Math.min(new Date(slot.end).getTime(), window.end);
  const span = Math.max(window.end - window.start, 1);
  const left = ((start - window.start) / span) * 100;
  const width = Math.max(((end - start) / span) * 100, 1.2);
  return { left: `${left}%`, width: `${width}%` };
}

/**
 * 周视图改成横向时间轴。月视图仍传入单日，走紧凑格子。
 * 传入 onSelect 且段未结束时，整段可点，用来新建或编辑临时覆盖。
 */
export function WeekTimeline({ days, slots, onSelect }: WeekTimelineProps) {
  const { t } = useLocale();
  const compact = days.length === 1;
  if (compact) {
    const day = days[0];
    const daySlots = slots.filter((slot) => slotOverlapsDay(slot, day));
    return (
      <section className="surface">
        <h3 className="border-b border-border px-3 py-2 font-data text-xs tabular-nums text-muted-foreground">{day}</h3>
        {daySlots.length === 0 ? (
          <p className="px-2 py-3 text-xs text-muted-foreground">这一天没有值班段。请管理员检查排班开始时间。</p>
        ) : (
          daySlots.map((slot) => {
            const content = (
              <>
                <span className="block text-[13px] font-medium">{slot.user}</span>
                <span
                  className="mt-1 block font-data text-[11px] tabular-nums text-muted-foreground"
                  title={`${formatShanghai(slot.start)} – ${formatShanghai(slot.end)}`}
                >
                  {formatShanghaiClock(slot.start)} – {formatShanghaiClock(slot.end)}
                </span>
                {slot.override ? <span className="mt-1 block text-xs text-muted-foreground">{t("overrides")}</span> : null}
              </>
            );
            if (!onSelect || slot.ended) {
              return (
                <div key={`${slot.start}-${slot.end}-${slot.user}`} className="border-b border-border px-3 py-2 last:border-b-0">
                  {content}
                  {slot.ended ? <span className="mt-1 block text-xs text-muted-foreground">已结束，只读</span> : null}
                </div>
              );
            }
            return (
              <button
                key={`${slot.start}-${slot.end}-${slot.user}`}
                type="button"
                className="block w-full border-b border-border px-3 py-2 text-left last:border-b-0 hover:bg-white/[0.03]"
                onClick={() => onSelect(slot)}
              >
                {content}
              </button>
            );
          })
        )}
      </section>
    );
  }

  const bars = mergeAdjacentSlots(slots);
  const users = [...new Set(bars.map((slot) => slot.user))];
  return (
    <section aria-label={t("timeline")} className="overflow-x-auto rounded-md border border-border bg-card">
      <div className="min-w-[56rem]">
        <div
          className="grid border-b border-border"
          style={{ gridTemplateColumns: `7.5rem repeat(${Math.max(days.length, 1)}, minmax(0, 1fr))` }}
        >
          <div className="px-3 py-2 text-xs text-muted-foreground">{t("oncallPerson")}</div>
          {days.map((day) => (
            <h3 key={day} className="border-l border-border px-2 py-2 font-data text-[11px] font-normal tabular-nums text-muted-foreground">
              {day}
            </h3>
          ))}
        </div>
        {users.length === 0 ? (
          <p className="px-3 py-4 text-xs text-muted-foreground">这一段没有值班。请管理员检查排班开始时间。</p>
        ) : (
          users.map((user) => {
            const userSlots = bars.filter((slot) => slot.user === user);
            return (
              <div key={user} className="grid border-b border-border last:border-b-0" style={{ gridTemplateColumns: "7.5rem 1fr" }}>
                <div className="flex items-center px-3 py-3 text-[13px]">{user}</div>
                <div className="relative h-12 border-l border-border">
                  {days.map((day, index) => (
                    <span
                      key={day}
                      className="absolute inset-y-0 border-l border-border/70"
                      style={{ left: `${(index / days.length) * 100}%` }}
                    />
                  ))}
                  {userSlots.map((slot) => {
                    const style = slotStyle(slot, days);
                    const clock = `${formatShanghaiClock(slot.start)} – ${formatShanghaiClock(slot.end)}`;
                    const label = `${slot.user}${slot.override ? ` ${t("overrides")}` : ""}${slot.ended ? " 已结束，只读" : ""} ${clock}`;
                    const className = `absolute top-2 h-8 truncate rounded-sm border px-2 text-left text-[11px] leading-8 ${
                      slot.override
                        ? "border-amber-500/20 bg-amber-500/10 text-amber-300"
                        : "border-white/10 bg-white/[0.06] text-foreground"
                    } ${slot.ended ? "opacity-50" : ""}`;
                    if (!onSelect || slot.ended) {
                      return (
                        <div key={`${slot.start}-${slot.end}-${slot.user}`} className={className} style={style} title={label} aria-label={label}>
                          {slot.user}
                          {slot.ended ? " · 已结束，只读" : ""}
                        </div>
                      );
                    }
                    return (
                      <button
                        key={`${slot.start}-${slot.end}-${slot.user}`}
                        type="button"
                        className={`${className} hover:border-white/15`}
                        style={style}
                        title={label}
                        aria-label={label}
                        onClick={() => onSelect(slot)}
                      >
                        {slot.user}
                      </button>
                    );
                  })}
                </div>
              </div>
            );
          })
        )}
      </div>
    </section>
  );
}
