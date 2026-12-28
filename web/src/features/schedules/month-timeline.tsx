import { shanghaiMondayIndex } from "@/lib/time";
import { WeekTimeline, type TimelineSlot } from "@/features/schedules/week-timeline";

const weekdays = ["一", "二", "三", "四", "五", "六", "日"];

type MonthTimelineProps = {
  monthLabel: string;
  days: string[];
  slots: TimelineSlot[];
  onSelect?: (slot: TimelineSlot) => void;
};

export function MonthTimeline({ monthLabel, days, slots, onSelect }: MonthTimelineProps) {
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
