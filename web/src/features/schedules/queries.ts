import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiJson, type ListResponse } from "@/lib/api";
import type { DirectoryUser } from "@/features/incidents/types";
import type {
  ChannelItem,
  EscalationPolicy,
  ScheduleDetail,
  ScheduleLayer,
  ScheduleOverride,
  TeamItem,
} from "@/features/schedules/types";

/** 与故障页共用 ["users"] 缓存键，两边改用户后能互相看到最新名单。 */
export function useScheduleUsersQuery() {
  return useQuery({
    queryKey: ["users"],
    queryFn: () => apiJson<ListResponse<DirectoryUser>>("/api/v1/users?page=1&page_size=100"),
  });
}

/** 排班详情列表。和值班台共用 ["schedules"]，改排班后两边一起刷新。 */
export function useScheduleListQuery() {
  return useQuery({
    queryKey: ["schedules"],
    queryFn: () => apiJson<ListResponse<ScheduleDetail>>("/api/v1/schedules?page=1&page_size=100"),
  });
}

/** 某张排班的临时覆盖列表。没有选中排班时 enabled: false，不发请求。 */
export function useOverridesQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["overrides", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () => apiJson<ScheduleOverride[]>(`/api/v1/schedules/${scheduleId}/overrides`),
  });
}

/** 某张排班的白班/夜班分层。没有选中排班时不发请求。 */
export function useScheduleLayersQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["schedule-layers", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () => apiJson<{ items: ScheduleLayer[] }>(`/api/v1/schedules/${scheduleId}/layers`),
  });
}

/** 当前值班、下一班和交接时间。没有选中排班时不发请求。queryKey 与值班台 ["oncall", id] 一致。 */
export function useScheduleOnCallQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["oncall", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () =>
      apiJson<{ user_id: string; next_user_id?: string; handoff_at?: string; override?: boolean }>(
        `/api/v1/schedules/${scheduleId}/oncall`,
      ),
  });
}

/** 升级策略列表。设置页绑服务时也用这份 ["escalation-policies"] 缓存。 */
export function useEscalationPoliciesQuery() {
  return useQuery({
    queryKey: ["escalation-policies"],
    queryFn: () => apiJson<ListResponse<EscalationPolicy>>("/api/v1/escalation-policies?page=1&page_size=100"),
  });
}

/** 团队列表。升级策略可以把某一级指到团队。 */
export function useTeamsQuery() {
  return useQuery({
    queryKey: ["teams"],
    queryFn: () => apiJson<ListResponse<TeamItem>>("/api/v1/teams?page=1&page_size=100"),
  });
}

/** 通知渠道选项。和设置页共用 ["channels"]。 */
export function useChannelOptionsQuery() {
  return useQuery({
    queryKey: ["channels"],
    queryFn: () => apiJson<ListResponse<ChannelItem>>("/api/v1/channels?page=1&page_size=100"),
  });
}

/**
 * 排班写操作。成功后同时失效 schedules / oncall / overrides，
 * 因为改轮转或覆盖都会立刻影响“当前值班人”和时间轴。
 */
export function useScheduleMutations() {
  const queryClient = useQueryClient();

  /** 排班写成功后失效相关缓存。invalidateQueries 会让正在展示的查询重新拉取。 */
  async function invalidateSchedules() {
    await queryClient.invalidateQueries({ queryKey: ["schedules"] });
    await queryClient.invalidateQueries({ queryKey: ["oncall"] });
    await queryClient.invalidateQueries({ queryKey: ["overrides"] });
    await queryClient.invalidateQueries({ queryKey: ["schedule-layers"] });
  }

  const createSchedule = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<ScheduleDetail>("/api/v1/schedules", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: invalidateSchedules,
  });

  const updateSchedule = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<ScheduleDetail>(`/api/v1/schedules/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: invalidateSchedules,
  });

  const deleteSchedule = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/schedules/${id}`, { method: "DELETE" }),
    onSuccess: invalidateSchedules,
  });

  const createOverride = useMutation({
    mutationFn: ({ scheduleId, body }: { scheduleId: string; body: unknown }) =>
      apiJson<ScheduleOverride>(`/api/v1/schedules/${scheduleId}/overrides`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    onSuccess: invalidateSchedules,
  });

  const updateOverride = useMutation({
    mutationFn: ({
      scheduleId,
      overrideId,
      body,
    }: {
      scheduleId: string;
      overrideId: string;
      body: unknown;
    }) =>
      apiJson<ScheduleOverride>(`/api/v1/schedules/${scheduleId}/overrides/${overrideId}`, {
        method: "PUT",
        body: JSON.stringify(body),
      }),
    onSuccess: invalidateSchedules,
  });

  const saveLayers = useMutation({
    mutationFn: ({ scheduleId, items }: { scheduleId: string; items: unknown[] }) =>
      apiJson<{ items: ScheduleLayer[] }>(`/api/v1/schedules/${scheduleId}/layers`, {
        method: "PUT",
        body: JSON.stringify({ items }),
      }),
    onSuccess: invalidateSchedules,
  });

  const deleteOverride = useMutation({
    mutationFn: ({ scheduleId, overrideId }: { scheduleId: string; overrideId: string }) =>
      apiJson<void>(`/api/v1/schedules/${scheduleId}/overrides/${overrideId}`, { method: "DELETE" }),
    onSuccess: invalidateSchedules,
  });

  return { createSchedule, updateSchedule, deleteSchedule, createOverride, updateOverride, deleteOverride, saveLayers };
}

/** 升级策略写操作。成功后只 invalidate 策略列表，不影响排班时间轴。 */
export function usePolicyMutations() {
  const queryClient = useQueryClient();

  async function invalidate() {
    await queryClient.invalidateQueries({ queryKey: ["escalation-policies"] });
  }

  const createPolicy = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<EscalationPolicy>("/api/v1/escalation-policies", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: invalidate,
  });

  const updatePolicy = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<EscalationPolicy>(`/api/v1/escalation-policies/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: invalidate,
  });

  const deletePolicy = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/escalation-policies/${id}`, { method: "DELETE" }),
    onSuccess: invalidate,
  });

  return { createPolicy, updatePolicy, deletePolicy };
}

/** 团队写操作。成功后 invalidate ["teams"]，策略表单里的团队下拉会更新。 */
export function useTeamMutations() {
  const queryClient = useQueryClient();

  async function invalidate() {
    await queryClient.invalidateQueries({ queryKey: ["teams"] });
  }

  const createTeam = useMutation({
    mutationFn: (body: unknown) => apiJson<TeamItem>("/api/v1/teams", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: invalidate,
  });

  const updateTeam = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<TeamItem>(`/api/v1/teams/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: invalidate,
  });

  const deleteTeam = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/teams/${id}`, { method: "DELETE" }),
    onSuccess: invalidate,
  });

  return { createTeam, updateTeam, deleteTeam };
}
