/**
 * 把 ISO 时间格式化成值班台统一时区 Asia/Shanghai。
 * 后端存 UTC，页面一律按上海时区展示，避免值班人电脑时区不同导致排班对不上。
 */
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

/** 排班格子用的时分，避免把完整日期堆进每一列。 */
export function formatShanghaiClock(iso?: string | null) {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(date);
}

/** 列表行用的短时间：当天只显示时分，跨天带上月日。 */
export function formatShanghaiShort(iso?: string | null) {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";
  const sameDay = shanghaiDate(date) === shanghaiDate();
  return new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    month: sameDay ? undefined : "2-digit",
    day: sameDay ? undefined : "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(date);
}

// en-CA 的日期格式正好是 YYYY-MM-DD，方便后续按字符串比较“哪一天”。
const shanghaiDay = new Intl.DateTimeFormat("en-CA", {
  timeZone: "Asia/Shanghai",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});

/** 返回某个时刻在上海时区的日历日，例如 2026-12-29。 */
export function shanghaiDate(date = new Date()) {
  return shanghaiDay.format(date);
}

/** 上海时区某一天的 00:00，用 +08:00 明确偏移，避免浏览器本地时区干扰。 */
export function shanghaiDayStart(day: string) {
  return new Date(`${day}T00:00:00+08:00`);
}

/** 在上海日历上加减天数。用毫秒加法即可，因为上海没有夏令时。 */
export function addShanghaiDays(day: string, count: number) {
  return shanghaiDate(new Date(shanghaiDayStart(day).getTime() + count * 24 * 60 * 60 * 1000));
}

/** 从 from 所在的上海日起，连续取出 count 天，供周视图时间轴使用。 */
export function nextShanghaiDays(count: number, from = new Date()) {
  const start = shanghaiDate(from);
  return Array.from({ length: count }, (_, index) => addShanghaiDays(start, index));
}

/** 取出 from 所在上海自然月的全部日期，供月视图排班使用。 */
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

/** 月视图标题，例如“2026年12月”。 */
export function shanghaiMonthLabel(from = new Date()) {
  const [year, month] = shanghaiDate(from).split("-");
  return `${year}年${Number(month)}月`;
}

/**
 * 返回某天是周几（周一为 0）。月历第一行要先空出前面的格子，才能让 1 号对齐到正确星期。
 */
export function shanghaiMondayIndex(day: string) {
  const weekday = new Intl.DateTimeFormat("en-US", {
    timeZone: "Asia/Shanghai",
    weekday: "short",
  }).format(shanghaiDayStart(day));
  const order = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
  const index = order.indexOf(weekday);
  return index >= 0 ? index : 0;
}

/**
 * 把 ISO 时间转成 <input type="datetime-local"> 需要的 YYYY-MM-DDTHH:mm。
 * datetime-local 本身不带时区，所以必须先按 Asia/Shanghai 拆出年月日时分。
 */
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

/**
 * 把 datetime-local 的值按上海时区解释，再转成 UTC ISO 字符串提交给后端。
 * 补上 +08:00 是关键：否则浏览器会按本机时区解析，排班开始时间会错。
 */
export function fromShanghaiInput(value: string) {
  if (!value) return "";
  const normalized = value.length === 16 ? `${value}:00` : value;
  const date = new Date(`${normalized}+08:00`);
  if (Number.isNaN(date.getTime())) return "";
  return date.toISOString();
}

/** 把秒数格式化成 1h 2m / 3m 4s，用于 MTTA、MTTR 等值班指标。 */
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

/** 把 0~1 的比率格式化成百分比，例如降噪比、认领率。 */
export function formatPercent(rate?: number | null) {
  if (rate == null || Number.isNaN(rate)) return "—";
  return `${(rate * 100).toFixed(1)}%`;
}

/**
 * 判断键盘事件是否发生在输入控件里。
 * 值班台快捷键 A/R 必须避开输入框，否则用户打字时会误认领或误关闭故障。
 */
export function isTypingTarget(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable;
}
