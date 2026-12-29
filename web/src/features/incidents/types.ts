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

/** 后端英文状态到中文展示文案。 */
export const statusLabel: Record<string, string> = {
  Triggered: "未认领",
  Acknowledged: "已认领",
  Snoozed: "已延时",
  Resolved: "已关闭",
  Suppressed: "已抑制",
};

/** 时间线动作到中文文案。未知 action 会原样显示，避免新事件类型把页面弄空白。 */
export const eventLabel: Record<string, string> = {
  create: "创建",
  ack: "认领",
  unack: "取消认领",
  snooze: "延时",
  reassign: "转交",
  resolve: "关闭",
  comment: "评论",
  escalate: "升级",
  notify: "通知",
  inhibited: "被抑制",
  silence_hit: "命中静默",
  suppressed: "已抑制",
  unsuppressed: "解除抑制",
};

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
export function incidentAttentionLabels(incident: Pick<Incident, "status" | "monitor_recovered" | "unclaimed" | "no_notify_target">) {
  const labels: string[] = [];
  if (incident.status === "Triggered" && incident.unclaimed) labels.push("无人认领");
  if (incident.no_notify_target) labels.push("无人可通知");
  if (incident.monitor_recovered && incident.status !== "Resolved") labels.push("监控已恢复");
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
