export function formatShanghai(iso?: string | null) {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(date);
}

const shanghaiDay = new Intl.DateTimeFormat("en-CA", {
  timeZone: "Asia/Shanghai",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});

export function shanghaiDate(date = new Date()) {
  return shanghaiDay.format(date);
}

export function shanghaiDayStart(day: string) {
  return new Date(`${day}T00:00:00+08:00`);
}

export function addShanghaiDays(day: string, count: number) {
  return shanghaiDate(new Date(shanghaiDayStart(day).getTime() + count * 24 * 60 * 60 * 1000));
}

export function nextShanghaiDays(count: number, from = new Date()) {
  const start = shanghaiDate(from);
  return Array.from({ length: count }, (_, index) => addShanghaiDays(start, index));
}

export function shanghaiMonthDays(from = new Date()) {
  const [year, month] = shanghaiDate(from).split("-");
  const prefix = `${year}-${month}`;
  const days: string[] = [];
  let cursor = `${prefix}-01`;
  while (cursor.startsWith(prefix)) {
    days.push(cursor);
    cursor = addShanghaiDays(cursor, 1);
  }
  return days;
}

export function shanghaiMonthLabel(from = new Date()) {
  const [year, month] = shanghaiDate(from).split("-");
  return `${year}年${Number(month)}月`;
}

export function shanghaiMondayIndex(day: string) {
  const weekday = new Intl.DateTimeFormat("en-US", {
    timeZone: "Asia/Shanghai",
    weekday: "short",
  }).format(shanghaiDayStart(day));
  const order = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
  const index = order.indexOf(weekday);
  return index >= 0 ? index : 0;
}

export function toShanghaiInput(iso?: string | null) {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: "Asia/Shanghai",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).formatToParts(date);
  const read = (type: Intl.DateTimeFormatPartTypes) => parts.find((part) => part.type === type)?.value ?? "";
  return `${read("year")}-${read("month")}-${read("day")}T${read("hour")}:${read("minute")}`;
}

export function fromShanghaiInput(value: string) {
  if (!value) return "";
  const normalized = value.length === 16 ? `${value}:00` : value;
  const date = new Date(`${normalized}+08:00`);
  if (Number.isNaN(date.getTime())) return "";
  return date.toISOString();
}

export function formatDuration(seconds?: number | null) {
  if (seconds == null || Number.isNaN(seconds)) return "—";
  const total = Math.max(0, Math.round(seconds));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const rest = total % 60;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${rest}s`;
  return `${rest}s`;
}

export function formatPercent(rate?: number | null) {
  if (rate == null || Number.isNaN(rate)) return "—";
  return `${(rate * 100).toFixed(1)}%`;
}

export function isTypingTarget(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable;
}
