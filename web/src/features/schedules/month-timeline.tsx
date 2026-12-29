import { shanghaiMondayIndex } from "@/lib/time";
import { WeekTimeline, type TimelineSlot } from "@/features/schedules/week-timeline";

/** 月视图星期标题。周一起始，和 shanghaiMondayIndex 的约定一致。 */
const weekdays = ["一", "二", "三", "四", "五", "六", "日"];

/** 月视图入参。days 是当月每一天的上海日期字符串；onSelect 缺省时格子只读。 */
type MonthTimelineProps = {
  monthLabel: string;
  days: string[];
  slots: TimelineSlot[];
  onSelect?: (slot: TimelineSlot) => void;
};

/**
 * 月视图：按周一起始排成 7 列。月初前面、月末后面用空格子补齐，
 * 每一天复用 WeekTimeline 的单日模式，避免再写一套值班段渲染。
 */
export function MonthTimeline({ monthLabel, days, slots, onSelect }: MonthTimelineProps) {
  // 月初按星期几补空格，月末补到整周，这样 7 列网格不会错位。
  const leading = days.length > 0 ? shanghaiMondayIndex(days[0]) : 0;
  const cells = [...Array.from({ length: leading }, () => ""), ...days];
  while (cells.length % 7 !== 0) cells.push("");

  return (
    <div className="space-y-3">
      <h2 className="text-base font-semibold">{monthLabel}</h2>
      <div className="grid grid-cols-7 gap-2">
        {weekdays.map((label) => (
          <p key={label} className="px-1 font-data text-xs text-muted-foreground">
            {label}
          </p>
        ))}
      </div>
      <div className="grid grid-cols-7 gap-2">
        {/* 有日期的格子复用周视图的单日模式；空字符串是补位格子，不可点。 */}
        {cells.map((day, index) =>
          day ? (
            <WeekTimeline key={day} days={[day]} slots={slots} onSelect={onSelect} />
          ) : (
            <div key={`pad-${index}`} className="min-h-16 border border-dashed border-border bg-muted/30" />
          ),
        )}
      </div>
    </div>
  );
}
