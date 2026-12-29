export type HeartbeatBeat = { ok: boolean; checked_at: string };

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
  monitors?: { name: string; status: string; heartbeat: HeartbeatBeat[]; events?: { at: string; status: string }[] }[];
};

export function statusLabel(status: string, enabled = true) {
  if (!enabled) return "已暂停";
  if (status === "up") return "正常";
  if (status === "global" || status === "down") return "故障";
  if (status === "partial") return "局部故障";
  if (status === "unknown") return "未知";
  return "等待首次检查";
}
