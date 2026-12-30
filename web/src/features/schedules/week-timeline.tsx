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

/**
 * 周视图时间轴。days 长度为 1 时给月视图当单日格子用。
 * 传入 onSelect 且段未结束时，整段可点，用来新建或编辑临时覆盖。
 */
export function WeekTimeline({ days, slots, onSelect }: WeekTimelineProps) {
  // 月视图传入单日时走紧凑布局，不再强制最小宽度，才能塞进 7 列格子。
  const compact = days.length === 1;
  return (
    <div className={compact ? undefined : "overflow-x-auto"}>
      <div
        className={compact ? "grid gap-2" : `grid gap-2 ${days.length > 7 ? "min-w-[84rem]" : "min-w-[56rem]"}`}
        style={{
          gridTemplateColumns: `repeat(${Math.max(days.length, 1)}, minmax(${compact ? "0" : "9rem"}, 1fr))`,
        }}
      >
        {days.map((day) => {
          // 跨午夜的值班段会同时出现在相邻两天，因为按上海日界做交集判断。
          const daySlots = slots.filter((slot) => slotOverlapsDay(slot, day));
          return (
            <section key={day} className="surface">
              <h3 className="border-b border-border px-3 py-2.5 font-data text-xs tabular-nums text-muted-foreground">{day}</h3>
              {daySlots.length === 0 ? (
                <p className="px-2 py-3 text-xs text-muted-foreground">这一天没有值班段。请管理员检查排班开始时间。</p>
              ) : (
                daySlots.map((slot) => {
                  const content = (
                    <>
                      <span className="block text-[13px] font-medium">{slot.user}</span>
                      {/* 格子里只放时分；完整时间放在 title，避免周视图被日期撑满。 */}
                      <span
                        className="mt-1 block font-data text-[11px] tabular-nums text-muted-foreground"
                        title={`${formatShanghai(slot.start)} – ${formatShanghai(slot.end)}`}
                      >
                        {formatShanghaiClock(slot.start)} – {formatShanghaiClock(slot.end)}
                      </span>
                      {slot.override ? <span className="mt-1 block text-xs text-muted-foreground">临时覆盖</span> : null}
                    </>
                  );
                  // 没有 onSelect（非管理员）或覆盖已结束：渲染只读块，不能点进去改。
                  if (!onSelect || slot.ended) {
                    return (
                      <div key={`${slot.start}-${slot.end}-${slot.user}`} className="border-b border-border px-3 py-2.5 last:border-b-0">
                        {content}
                        {slot.ended ? <span className="mt-1 block text-xs text-muted-foreground">已结束，只读</span> : null}
                      </div>
                    );
                  }
                  return (
                    <button
                      key={`${slot.start}-${slot.end}-${slot.user}`}
                      type="button"
                      className="block w-full border-b border-border px-3 py-2.5 text-left last:border-b-0 hover:bg-muted/50"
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
