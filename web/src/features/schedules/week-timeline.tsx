import { formatShanghai } from "@/lib/time";

export type TimelineSlot = {
  user: string;
  start: string;
  end: string;
  override?: boolean;
  ended?: boolean;
};

type WeekTimelineProps = {
  days: string[];
  slots: TimelineSlot[];
  onSelect?: (slot: TimelineSlot) => void;
};

function dayBounds(day: string) {
  const start = new Date(`${day}T00:00:00+08:00`).getTime();
  return { start, end: start + 24 * 60 * 60 * 1000 };
}

function slotOverlapsDay(slot: TimelineSlot, day: string) {
  const bounds = dayBounds(day);
  const start = new Date(slot.start).getTime();
  const end = new Date(slot.end).getTime();
  return start < bounds.end && end > bounds.start;
}

export function WeekTimeline({ days, slots, onSelect }: WeekTimelineProps) {
  const compact = days.length === 1;
  return (
    <div className={compact ? undefined : "overflow-x-auto"}>
      <div
        className={compact ? "grid gap-2" : "grid min-w-[56rem] gap-2"}
        style={{
          gridTemplateColumns: `repeat(${Math.max(days.length, 1)}, minmax(${compact ? "0" : "7.5rem"}, 1fr))`,
        }}
      >
        {days.map((day) => {
          const daySlots = slots.filter((slot) => slotOverlapsDay(slot, day));
          return (
            <section key={day} className="border border-border bg-card">
              <h3 className="border-b border-border px-2 py-2 font-data text-xs text-muted-foreground">{day}</h3>
              {daySlots.length === 0 ? (
                <p className="px-2 py-3 text-xs text-muted-foreground">这一天没有值班段。请管理员检查排班开始时间。</p>
              ) : (
                daySlots.map((slot) => {
                  const content = (
                    <>
                      <span className="block text-sm font-medium">{slot.user}</span>
                      <span className="mt-1 block font-data text-[11px] text-muted-foreground">
                        {formatShanghai(slot.start)}
                      </span>
                      <span className="block font-data text-[11px] text-muted-foreground">{formatShanghai(slot.end)}</span>
                      {slot.override ? <span className="mt-1 block text-xs text-signal">临时覆盖</span> : null}
                    </>
                  );
                  if (!onSelect || slot.ended) {
                    return (
                      <div key={`${slot.start}-${slot.end}-${slot.user}`} className="border-b border-border px-2 py-2 last:border-b-0">
                        {content}
                        {slot.ended ? <span className="mt-1 block text-xs text-muted-foreground">已结束，只读</span> : null}
                      </div>
                    );
                  }
                  return (
                    <button
                      key={`${slot.start}-${slot.end}-${slot.user}`}
                      type="button"
                      className="block w-full border-b border-border px-2 py-2 text-left last:border-b-0 hover:bg-muted"
                      onClick={() => onSelect(slot)}
                    >
                      {content}
                    </button>
                  );
                })
              )}
            </section>
          );
        })}
      </div>
    </div>
  );
}
