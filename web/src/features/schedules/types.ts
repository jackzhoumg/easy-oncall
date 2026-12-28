export type ScheduleRotation = "daily" | "weekly" | "hours";

export type ScheduleDetail = {
  id: string;
  name: string;
  rotation: ScheduleRotation;
  interval_hours?: number;
  participants: string[];
  starts_at: string;
};

export type ScheduleOverride = {
  id: string;
  schedule_id: string;
  user_id: string;
  starts_at: string;
  ends_at: string;
};

export type EscalationStep = {
  id?: string;
  step_order: number;
  wait_seconds: number;
  target_type: "user" | "team" | "schedule";
  target_id: string;
};

export type EscalationPolicy = {
  id: string;
  name: string;
  ack_timeout_seconds: number;
  ack_escalate_seconds: number;
  loop_last_level: boolean;
  app_channel_id?: string;
  group_channel_id?: string;
  steps: EscalationStep[];
};

export type TeamItem = {
  id: string;
  name: string;
  member_ids: string[];
};

export type ChannelItem = {
  id: string;
  name: string;
  type: string;
  secret_suffix: string;
  enabled: boolean;
};
