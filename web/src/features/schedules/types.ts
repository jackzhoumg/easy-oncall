/** 轮转方式：按天、按周，或按固定小时数。 */
export type ScheduleRotation = "daily" | "weekly" | "hours";

/** 一张值班表。participants 的顺序就是轮转顺序。 */
export type ScheduleDetail = {
  id: string;
  name: string;
  rotation: ScheduleRotation;
  interval_hours?: number;
  participants: string[];
  starts_at: string;
  weekday_mask?: number;
  handoff_notify?: boolean;
};

export type ScheduleLayer = {
  id?: string;
  name: string;
  rotation: ScheduleRotation;
  interval_hours?: number;
  participants: string[];
  starts_at: string;
  start_hour: number;
  end_hour: number;
  weekday_mask: number;
};

/** 临时覆盖：在 [starts_at, ends_at) 内由指定人替班，优先级高于正常轮转。 */
export type ScheduleOverride = {
  id: string;
  schedule_id: string;
  user_id: string;
  starts_at: string;
  ends_at: string;
};

/** 升级策略的一级。wait_seconds 是这一级无人认领后等多久再升到下一级。 */
export type EscalationStep = {
  id?: string;
  step_order: number;
  wait_seconds: number;
  target_type: "user" | "team" | "schedule";
  target_id: string;
};

/** 升级策略。ack_timeout 是未认领超时，ack_escalate 是认领后仍未关闭的再升级间隔。 */
export type EscalationPolicy = {
  id: string;
  name: string;
  ack_timeout_seconds: number;
  ack_escalate_seconds: number;
  loop_last_level: boolean;
  app_channel_id?: string;
  group_channel_id?: string;
  notify_delay_seconds?: number;
  message_template?: string;
  steps: EscalationStep[];
};

/** 团队。升级策略的某一级可以指向团队，由后端展开成成员。 */
export type TeamItem = {
  id: string;
  name: string;
  member_ids: string[];
};

/** 排班页用的渠道摘要。secret_suffix 已脱敏，完整密钥不出现在这里。 */
export type ChannelItem = {
  id: string;
  name: string;
  type: string;
  secret_suffix: string;
  enabled: boolean;
};
