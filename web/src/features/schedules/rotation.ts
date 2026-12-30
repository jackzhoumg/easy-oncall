import type { TimelineSlot } from "@/features/schedules/week-timeline";
import type { ScheduleDetail, ScheduleLayer, ScheduleOverride } from "@/features/schedules/types";
import { shanghaiDate, shanghaiDayStart } from "@/lib/time";

const shanghaiHourFmt = new Intl.DateTimeFormat("en-GB", {
  timeZone: "Asia/Shanghai",
  hour: "2-digit",
  hour12: false,
});
const shanghaiWeekdayFmt = new Intl.DateTimeFormat("en-US", {
  timeZone: "Asia/Shanghai",
  weekday: "short",
});
const weekdayIndex: Record<string, number> = { Sun: 0, Mon: 1, Tue: 2, Wed: 3, Thu: 4, Fri: 5, Sat: 6 };

function shanghaiHour(at: Date) {
  return Number(shanghaiHourFmt.format(at));
}

function weekdayAllowed(mask: number | undefined, at: Date) {
  const bits = !mask || mask <= 0 ? 127 : mask;
  const day = weekdayIndex[shanghaiWeekdayFmt.format(at)] ?? 0;
  return (bits & (1 << day)) !== 0;
}

function hourInWindow(hour: number, start: number, end: number) {
  if (start === end) return true;
  if (start < end) return hour >= start && hour < end;
  return hour >= start || hour < end;
}

function matchLayer(layers: ScheduleLayer[], at: Date) {
  const hour = shanghaiHour(at);
  return layers.find((layer) => hourInWindow(hour, layer.start_hour, layer.end_hour) && weekdayAllowed(layer.weekday_mask, at));
}

function layerAsSchedule(layer: ScheduleLayer): ScheduleDetail {
  return {
    id: layer.id ?? layer.name,
    name: layer.name,
    rotation: layer.rotation,
    interval_hours: layer.interval_hours,
    participants: layer.participants,
    starts_at: layer.starts_at,
    weekday_mask: layer.weekday_mask,
  };
}

/** 把轮转规则换成毫秒周期。非法配置返回 0，调用方视为算不出值班人。 */
function rotationPeriodMs(schedule: ScheduleDetail) {
  if (schedule.rotation === "daily") return 24 * 60 * 60 * 1000;
  if (schedule.rotation === "weekly") return 7 * 24 * 60 * 60 * 1000;
  if (schedule.rotation === "hours" && schedule.interval_hours && schedule.interval_hours > 0) {
    return schedule.interval_hours * 60 * 60 * 1000;
  }
  return 0;
}

/**
 * 计算某一时刻谁在值班。
 * 先看覆盖（后写的优先），没有覆盖再按 (at - starts_at) / period 对参与人取模。
 * 覆盖区间是左闭右开 [start, end)。
 */
export function onCallAt(
  schedule: ScheduleDetail,
  overrides: ScheduleOverride[],
  at: Date,
  layers: ScheduleLayer[] = [],
) {
  const atMs = at.getTime();
  // 从后往前扫覆盖：后写入的优先，和后端“后写覆盖先匹配”对齐。
  for (let index = overrides.length - 1; index >= 0; index -= 1) {
    const override = overrides[index];
    const start = new Date(override.starts_at).getTime();
    const end = new Date(override.ends_at).getTime();
    if (!override.user_id || !(end > start)) return null;
    if (atMs >= start && atMs < end) {
      return { userId: override.user_id, override: true };
    }
  }
  const active = layers.length > 0 ? matchLayer(layers, at) : undefined;
  if (layers.length > 0 && !active) return null;
  const current = active ? layerAsSchedule(active) : schedule;
  if (!weekdayAllowed(current.weekday_mask, at) || current.participants.length === 0) return null;
  const period = rotationPeriodMs(current);
  if (period <= 0) return null;
  const start = new Date(current.starts_at).getTime();
  if (Number.isNaN(start) || atMs < start) return null;
  // 从排班开始时刻起，每过一个周期换下一个人；对参与人数取模实现循环轮转。
  const slot = Math.floor((atMs - start) / period);
  const userId = current.participants[slot % current.participants.length];
  return userId ? { userId, override: false } : null;
}

/**
 * 收集时间轴上所有“可能换人”的时刻：窗口边界、上海日切、轮转切换点、覆盖起止。
 * 相邻变化点之间值班人不变，这样就能切出一段段 slot。
 */
function collectChangePoints(
  schedule: ScheduleDetail,
  overrides: ScheduleOverride[],
  days: string[],
  windowStart: number,
  windowEnd: number,
  layers: ScheduleLayer[] = [],
) {
  const points = new Set<number>([windowStart, windowEnd]);
  for (const day of days) {
    const dayStart = shanghaiDayStart(day).getTime();
    if (dayStart > windowStart && dayStart < windowEnd) points.add(dayStart);
    for (const hour of [9, 21, ...layers.flatMap((layer) => [layer.start_hour, layer.end_hour])]) {
      if (hour <= 0 || hour >= 24) continue;
      const at = shanghaiDayStart(day).getTime() + hour * 60 * 60 * 1000;
      if (at > windowStart && at < windowEnd) points.add(at);
    }
  }
  const rotations = layers.length > 0 ? layers.map(layerAsSchedule) : [schedule];
  for (const item of rotations) {
    const period = rotationPeriodMs(item);
    const scheduleStart = new Date(item.starts_at).getTime();
    if (period > 0 && !Number.isNaN(scheduleStart)) {
      let cursor = scheduleStart;
      if (cursor < windowStart) {
        const steps = Math.floor((windowStart - cursor) / period);
        cursor += steps * period;
      }
      while (cursor < windowEnd) {
        if (cursor > windowStart) points.add(cursor);
        cursor += period;
      }
    }
  }
  for (const override of overrides) {
    const start = new Date(override.starts_at).getTime();
    const end = new Date(override.ends_at).getTime();
    if (start > windowStart && start < windowEnd) points.add(start);
    if (end > windowStart && end < windowEnd) points.add(end);
  }
  return [...points].sort((left, right) => left - right);
}

/**
 * 把排班 + 覆盖切成时间轴片段。同一天、同一人、同一覆盖标记且首尾相接的段会合并，
 * 避免日切和轮转点把一段连续值班拆得太碎。
 */
export function buildTimelineSlots(
  schedule: ScheduleDetail,
  overrides: ScheduleOverride[],
  days: string[],
  nameOf: (userId: string) => string,
  layers: ScheduleLayer[] = [],
): TimelineSlot[] {
  if (days.length === 0) return [];
  // 窗口按上海日界：从第一天 00:00 到最后一天 24:00。
  const windowStart = shanghaiDayStart(days[0]).getTime();
  const windowEnd = shanghaiDayStart(days[days.length - 1]).getTime() + 24 * 60 * 60 * 1000;
  const points = collectChangePoints(schedule, overrides, days, windowStart, windowEnd, layers);
  const slots: TimelineSlot[] = [];

  for (let index = 0; index < points.length - 1; index += 1) {
    const start = points[index];
    const end = points[index + 1];
    if (!(end > start)) continue;
    const current = onCallAt(schedule, overrides, new Date(start), layers);
    if (!current) continue;
    const user = nameOf(current.userId);
    const previous = slots[slots.length - 1];
    const sameDay = previous && shanghaiDate(new Date(previous.start)) === shanghaiDate(new Date(start));
    if (
      previous &&
      sameDay &&
      previous.user === user &&
      previous.override === current.override &&
      previous.end === new Date(start).toISOString()
    ) {
      previous.end = new Date(end).toISOString();
      continue;
    }
    slots.push({
      user,
      start: new Date(start).toISOString(),
      end: new Date(end).toISOString(),
      override: current.override,
    });
  }
  return slots;
}
