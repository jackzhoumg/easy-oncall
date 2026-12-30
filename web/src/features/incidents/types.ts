/** 故障状态机：未认领 → 已认领 / 已延时 → 已关闭；静默命中则为已抑制。 */
export type IncidentStatus = "Triggered" | "Acknowledged" | "Snoozed" | "Resolved" | "Suppressed";

/** 列表里的故障摘要。version 用于乐观并发：提交动作时带上，避免覆盖别人刚改过的状态。 */
export type Incident = {
  id: string;
  service_id?: string;
  fingerprint?: string;
  alert_name?: string;
  title: string;
  severity: string;
  status: string;
  assignee_id?: string;
  acknowledged_at?: string;
  resolved_at?: string;
  snoozed_until?: string;
  occurrence_count?: number;
  version?: number;
  created_at?: string;
  updated_at?: string;
  monitor_recovered?: boolean;
  unclaimed?: boolean;
  no_notify_target?: boolean;
};

/** 故障时间线上的一条事件，例如认领、升级、通知。 */
export type IncidentEvent = {
  id: string;
  actor_id?: string;
  source: string;
  action: string;
  detail?: unknown;
  created_at: string;
};

/** 聚合进这条故障的原始 Alert。fingerprint 相同的告警会被降噪合并。 */
export type IncidentAlert = {
  id: string;
  fingerprint: string;
  title: string;
  severity: string;
  status: string;
  integration_id?: string;
  integration_name?: string;
};

/** 知识库推荐。故障详情按服务和标签匹配后附在抽屉里。 */
export type IncidentRecommendation = {
  id: string;
  title: string;
  body: string;
  service_id?: string;
  matchers: Record<string, string>;
};

/** 详情 = 摘要 + 事件时间线 + 关联 Alert + 知识库推荐。 */
export type IncidentDetail = Incident & {
  events: IncidentEvent[];
  alerts: IncidentAlert[];
  recommendations?: IncidentRecommendation[];
};

/** 用户目录条目。页面用 display_name 展示，提交仍用 id。 */
export type DirectoryUser = {
  id: string;
  username: string;
  role: string;
  display_name: string;
};

/** 服务摘要。故障筛选和统计过滤只需要 id 和名称。 */
export type ServiceItem = {
  id: string;
  name: string;
};

/** 排班摘要。抽屉转交和值班台查当前值班人用。 */
export type ScheduleItem = {
  id: string;
  name: string;
};

const statusLabelZh: Record<string, string> = {
  Triggered: "未认领",
  Acknowledged: "已认领",
  Snoozed: "已延时",
  Resolved: "已解决",
  Suppressed: "已抑制",
};

const statusLabelEn: Record<string, string> = {
  Triggered: "Unacknowledged",
  Acknowledged: "Acknowledged",
  Snoozed: "Snoozed",
  Resolved: "Resolved",
  Suppressed: "Suppressed",
};

const eventLabelZh: Record<string, string> = {
  create: "创建",
  ack: "认领",
  unack: "取消认领",
  snooze: "延时",
  reassign: "转交",
  resolve: "解决",
  comment: "评论",
  escalate: "升级",
  notify: "通知",
  notified: "已通知",
  notify_failed: "通知失败",
  notify_fallback: "改由群通知",
  escalation_started: "开始升级",
  escalation_exhausted: "升级结束",
  no_notify_target: "没有可通知对象",
  inhibited: "被抑制",
  silence_hit: "命中静默",
  suppressed: "已抑制",
  unsuppressed: "解除抑制",
};

const eventLabelEn: Record<string, string> = {
  create: "Created",
  ack: "Acknowledged",
  unack: "Unacknowledged",
  snooze: "Snoozed",
  reassign: "Reassigned",
  resolve: "Resolved",
  comment: "Comment",
  escalate: "Escalated",
  notify: "Notify",
  notified: "Notified",
  notify_failed: "Notification failed",
  notify_fallback: "Fell back to channel",
  escalation_started: "Escalation started",
  escalation_exhausted: "Escalation ended",
  no_notify_target: "No notification target",
  inhibited: "Inhibited",
  silence_hit: "Silence matched",
  suppressed: "Suppressed",
  unsuppressed: "Unsuppressed",
};

/** 后端英文状态到当前语言的展示文案。 */
export function statusLabel(status: string, locale: "zh" | "en" = "zh") {
  return (locale === "en" ? statusLabelEn : statusLabelZh)[status] ?? status;
}

/** 时间线动作到当前语言文案。未知 action 会原样显示，避免新事件类型把页面弄空白。 */
export function eventLabel(action: string, locale: "zh" | "en" = "zh") {
  return (locale === "en" ? eventLabelEn : eventLabelZh)[action] ?? action;
}

/** 列表用的动态时长。未关闭故障按秒递增，方便值班台扫一眼看出拖了多久。 */
export function incidentLiveDuration(createdAt?: string, resolvedAt?: string, now = Date.now()) {
  if (!createdAt) return "—";
  const start = new Date(createdAt).getTime();
  if (Number.isNaN(start)) return "—";
  const end = resolvedAt ? new Date(resolvedAt).getTime() : now;
  if (Number.isNaN(end) || end < start) return "—";
  const total = Math.floor((end - start) / 1000);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  if (hours > 0) return `${hours}h ${String(minutes).padStart(2, "0")}m`;
  return `${minutes}m ${String(seconds).padStart(2, "0")}s`;
}

/** 故障从创建到关闭（或此刻）持续了多久，给现场页看处理是否拖太久。 */
export function incidentDuration(createdAt?: string, resolvedAt?: string, now = Date.now()) {
  if (!createdAt) return "—";
  const start = new Date(createdAt).getTime();
  if (Number.isNaN(start)) return "—";
  const end = resolvedAt ? new Date(resolvedAt).getTime() : now;
  if (Number.isNaN(end) || end < start) return "—";
  const minutes = Math.floor((end - start) / 60000);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours < 48) return rest ? `${hours} 小时 ${rest} 分钟` : `${hours} 小时`;
  const days = Math.floor(hours / 24);
  return `${days} 天 ${hours % 24} 小时`;
}

/** 旧数据可能没有 version，提交时至少带 1，避免后端当成缺字段。 */
export function incidentVersion(incident: Pick<Incident, "version">) {
  return incident.version && incident.version > 0 ? incident.version : 1;
}

/** 只有未认领故障可以 ack。 */
export function canAck(status: string) {
  return status === "Triggered";
}

/** 只有已认领故障可以取消认领，回到未认领。 */
export function canUnack(status: string) {
  return status === "Acknowledged";
}

/**
 * 需要值班人额外注意的标签：无人认领、无人可通知、监控已恢复但故障还没关。
 * 这些不是状态机状态，而是运营侧的提醒。
 */
export function incidentAttentionLabels(
  incident: Pick<Incident, "status" | "monitor_recovered" | "unclaimed" | "no_notify_target">,
  locale: "zh" | "en" = "zh",
) {
  const labels: string[] = [];
  if (incident.status === "Triggered" && incident.unclaimed) labels.push(locale === "en" ? "Unacknowledged" : "待认领");
  if (incident.no_notify_target) labels.push(locale === "en" ? "No notification target" : "没有可通知对象");
  if (incident.monitor_recovered && incident.status !== "Resolved") labels.push(locale === "en" ? "Check recovered" : "监控已恢复");
  return labels;
}

/** 只有已认领故障可以延时。未认领应先 ack，已关闭不能再延。 */
export function canSnooze(status: string) {
  return status === "Acknowledged";
}

/** 未认领、已认领、已延时都可以关闭。已抑制和已关闭不能再关。 */
export function canResolve(status: string) {
  return status === "Triggered" || status === "Acknowledged" || status === "Snoozed";
}

/** 未关闭：值班台“进行中”列表用这个判断，已抑制也算还开着。 */
export function isOpenIncident(status: string) {
  return status !== "Resolved";
}

/** 关联告警状态。接口仍是 firing/resolved，抽屉里给值班人看中文。 */
export function alertStatusLabel(status: string, locale: "zh" | "en" = "zh") {
  if (status === "firing") return locale === "en" ? "Firing" : "告警中";
  if (status === "resolved") return locale === "en" ? "Recovered" : "已恢复";
  return status;
}

/** 监控失败标题里的内部错误码翻成值班人能看懂的话。 */
export function displayIncidentTitle(title: string, locale: "zh" | "en" = "zh") {
  if (locale === "en") {
    return title
      .replace("拨测失败：private_target_denied", "Check failed: private target is not allowed")
      .replace("拨测失败：target_denied", "Check failed: target is not allowed")
      .replace("拨测失败：missing_name", "Check failed: host name is missing")
      .replace("监控失败：private_target_denied", "Check failed: private target is not allowed")
      .replace("监控失败：target_denied", "Check failed: target is not allowed")
      .replace("监控失败：missing_name", "Check failed: host name is missing");
  }
  return title
    .replace("拨测失败：private_target_denied", "监控失败：不允许探测内网目标")
    .replace("拨测失败：target_denied", "监控失败：不允许探测该目标")
    .replace("拨测失败：missing_name", "监控失败：缺少域名")
    .replace("监控失败：private_target_denied", "监控失败：不允许探测内网目标")
    .replace("监控失败：target_denied", "监控失败：不允许探测该目标")
    .replace("监控失败：missing_name", "监控失败：缺少域名");
}
