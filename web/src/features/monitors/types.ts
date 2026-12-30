export type HeartbeatBeat = { ok: boolean; checked_at: string; latency_ms?: number; error?: string };

export type Monitor = {
  id: string;
  name: string;
  type: string;
  enabled: boolean;
  spec: Record<string, unknown>;
  service_id: string;
  severity: string;
  interval_seconds: number;
  timeout_seconds: number;
  last_status: string;
  last_latency_ms?: number;
  last_checked_at?: string;
  probe_ids: string[];
  heartbeat: HeartbeatBeat[];
  uptime_24h?: number;
  fail_threshold?: number;
  consecutive_fail?: number;
  heartbeat_url?: string;
  heartbeat_token?: string;
};

export type Probe = {
  id: string;
  name: string;
  location: string;
  allow_private_targets: boolean;
  status: string;
  last_heartbeat_at?: string;
  monitor_count: number;
  register_token?: string;
  install_command?: string;
};

export type StatusPage = {
  id: string;
  name: string;
  slug: string;
  public: boolean;
  monitor_ids: string[];
  monitors?: {
    name: string;
    status: string;
    type?: string;
    last_latency_ms?: number;
    uptime_24h?: number;
    heartbeat: HeartbeatBeat[];
    events?: { at: string; status: string }[];
  }[];
};

export function statusLabel(status: string, enabled = true, locale: "zh" | "en" = "zh") {
  if (locale === "en") {
    if (!enabled) return "Paused";
    if (status === "up") return "Healthy";
    if (status === "global" || status === "down") return "Down";
    if (status === "partial") return "Partial";
    if (status === "unknown") return "Unknown";
    return "Waiting for first check";
  }
  if (!enabled) return "已暂停";
  if (status === "up") return "正常";
  if (status === "global" || status === "down") return "故障";
  if (status === "partial") return "局部故障";
  if (status === "unknown") return "未知";
  return "等待首次检查";
}

/** 状态点颜色。正常用绿，故障用红，局部故障用琥珀，暂停用灰。 */
export function statusTone(status: string, enabled = true) {
  if (!enabled) return "bg-muted-foreground";
  if (status === "up") return "bg-ok";
  if (status === "partial") return "bg-p2";
  if (status === "global" || status === "down") return "bg-p1";
  return "bg-muted-foreground";
}

/** 状态文字颜色。拨测成功必须是绿色，值班扫一眼就能和故障分开。 */
export function statusTextTone(status: string, enabled = true) {
  if (!enabled) return "text-muted-foreground";
  if (status === "up") return "text-ok";
  if (status === "partial") return "text-p2";
  if (status === "global" || status === "down") return "text-p1";
  return "text-muted-foreground";
}

/** 探针在线状态文案。接口仍返回 online/offline，页面不要直接甩英文。 */
export function probeStatusLabel(status: string) {
  if (status === "online") return "在线";
  if (status === "offline") return "离线";
  return status;
}

/** 探针部署位置。internal/external 是接口枚举，页面给值班人看中文。 */
export function probeLocationLabel(location: string) {
  if (location === "internal") return "内网";
  if (location === "external") return "外网";
  return location;
}

export function formatUptime(value?: number) {
  if (value == null || Number.isNaN(value)) return "—";
  return `${value.toFixed(value >= 99.95 ? 2 : 1)}%`;
}

export function monitorTarget(monitor: Pick<Monitor, "type" | "spec">) {
  const spec = monitor.spec ?? {};
  if (typeof spec.url === "string" && spec.url) return spec.url;
  if (typeof spec.name === "string" && spec.name) return spec.name;
  if (typeof spec.host === "string" && spec.host) {
    return spec.port ? `${spec.host}:${spec.port}` : spec.host;
  }
  return monitor.type;
}
