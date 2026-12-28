import type { TimelineSlot } from "@/features/schedules/week-timeline";
import type { ScheduleDetail, ScheduleOverride } from "@/features/schedules/types";
import { shanghaiDate, shanghaiDayStart } from "@/lib/time";

function rotationPeriodMs(schedule: ScheduleDetail) {
  if (schedule.rotation === "daily") return 24 * 60 * 60 * 1000;
  if (schedule.rotation === "weekly") return 7 * 24 * 60 * 60 * 1000;
  if (schedule.rotation === "hours" && schedule.interval_hours && schedule.interval_hours > 0) {
    return schedule.interval_hours * 60 * 60 * 1000;
  }
  return 0;
}

export function onCallAt(schedule: ScheduleDetail, overrides: ScheduleOverride[], at: Date) {
  if (schedule.participants.length === 0) return null;
  const atMs = at.getTime();
  for (let index = overrides.length - 1; index >= 0; index -= 1) {
    const override = overrides[index];
    const start = new Date(override.starts_at).getTime();
    const end = new Date(override.ends_at).getTime();
    if (!override.user_id || !(end > start)) return null;
    if (atMs >= start && atMs < end) {
      return { userId: override.user_id, override: true };
    }
  }
  const period = rotationPeriodMs(schedule);
  if (period <= 0) return null;
  const start = new Date(schedule.starts_at).getTime();
  if (Number.isNaN(start) || atMs < start) return null;
  const slot = Math.floor((atMs - start) / period);
  const userId = schedule.participants[slot % schedule.participants.length];
  return userId ? { userId, override: false } : null;
}

function collectChangePoints(
  schedule: ScheduleDetail,
  overrides: ScheduleOverride[],
  days: string[],
  windowStart: number,
  windowEnd: number,
) {
  const points = new Set<number>([windowStart, windowEnd]);
  for (const day of days) {
    const dayStart = shanghaiDayStart(day).getTime();
    if (dayStart > windowStart && dayStart < windowEnd) points.add(dayStart);
  }
  const period = rotationPeriodMs(schedule);
  const scheduleStart = new Date(schedule.starts_at).getTime();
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
  for (const override of overrides) {
    const start = new Date(override.starts_at).getTime();
    const end = new Date(override.ends_at).getTime();
    if (start > windowStart && start < windowEnd) points.add(start);
    if (end > windowStart && end < windowEnd) points.add(end);
  }
  return [...points].sort((left, right) => left - right);
}

export function buildTimelineSlots(
  schedule: ScheduleDetail,
  overrides: ScheduleOverride[],
  days: string[],
  nameOf: (userId: string) => string,
): TimelineSlot[] {
  if (days.length === 0) return [];
  const windowStart = shanghaiDayStart(days[0]).getTime();
  const windowEnd = shanghaiDayStart(days[days.length - 1]).getTime() + 24 * 60 * 60 * 1000;
  const points = collectChangePoints(schedule, overrides, days, windowStart, windowEnd);
  const slots: TimelineSlot[] = [];

  for (let index = 0; index < points.length - 1; index += 1) {
    const start = points[index];
    const end = points[index + 1];
    if (!(end > start)) continue;
    const current = onCallAt(schedule, overrides, new Date(start));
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
