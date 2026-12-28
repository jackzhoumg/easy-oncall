export type IncidentStatus = "Triggered" | "Acknowledged" | "Snoozed" | "Resolved" | "Suppressed";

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
};

export type IncidentEvent = {
  id: string;
  actor_id?: string;
  source: string;
  action: string;
  detail?: unknown;
  created_at: string;
};

export type IncidentAlert = {
  id: string;
  fingerprint: string;
  title: string;
  severity: string;
  status: string;
};

export type IncidentDetail = Incident & {
  events: IncidentEvent[];
  alerts: IncidentAlert[];
};

export type DirectoryUser = {
  id: string;
  username: string;
  role: string;
  display_name: string;
};

export type ServiceItem = {
  id: string;
  name: string;
};

export type ScheduleItem = {
  id: string;
  name: string;
};

export const statusLabel: Record<string, string> = {
  Triggered: "未认领",
  Acknowledged: "已认领",
  Snoozed: "已延时",
  Resolved: "已关闭",
  Suppressed: "已抑制",
};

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
};

export function incidentVersion(incident: Pick<Incident, "version">) {
  return incident.version && incident.version > 0 ? incident.version : 1;
}

export function canAck(status: string) {
  return status === "Triggered";
}

export function canSnooze(status: string) {
  return status === "Acknowledged";
}

export function canResolve(status: string) {
  return status === "Triggered" || status === "Acknowledged" || status === "Snoozed";
}

export function isOpenIncident(status: string) {
  return status !== "Resolved";
}
