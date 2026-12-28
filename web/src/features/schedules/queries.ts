import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiJson, type ListResponse } from "@/lib/api";
import type { DirectoryUser } from "@/features/incidents/types";
import type {
  ChannelItem,
  EscalationPolicy,
  ScheduleDetail,
  ScheduleOverride,
  TeamItem,
} from "@/features/schedules/types";

export function useScheduleUsersQuery() {
  return useQuery({
    queryKey: ["users"],
    queryFn: () => apiJson<ListResponse<DirectoryUser>>("/api/v1/users?page=1&page_size=100"),
  });
}

export function useScheduleListQuery() {
  return useQuery({
    queryKey: ["schedules"],
    queryFn: () => apiJson<ListResponse<ScheduleDetail>>("/api/v1/schedules?page=1&page_size=100"),
  });
}

export function useOverridesQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["overrides", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () => apiJson<ScheduleOverride[]>(`/api/v1/schedules/${scheduleId}/overrides`),
  });
}

export function useScheduleOnCallQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["oncall", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () => apiJson<{ user_id: string }>(`/api/v1/schedules/${scheduleId}/oncall`),
  });
}

export function useEscalationPoliciesQuery() {
  return useQuery({
    queryKey: ["escalation-policies"],
    queryFn: () => apiJson<ListResponse<EscalationPolicy>>("/api/v1/escalation-policies?page=1&page_size=100"),
  });
}

export function useTeamsQuery() {
  return useQuery({
    queryKey: ["teams"],
    queryFn: () => apiJson<ListResponse<TeamItem>>("/api/v1/teams?page=1&page_size=100"),
  });
}

export function useChannelOptionsQuery() {
  return useQuery({
    queryKey: ["channels"],
    queryFn: () => apiJson<ListResponse<ChannelItem>>("/api/v1/channels?page=1&page_size=100"),
  });
}

export function useScheduleMutations() {
  const queryClient = useQueryClient();

  async function invalidateSchedules() {
    await queryClient.invalidateQueries({ queryKey: ["schedules"] });
    await queryClient.invalidateQueries({ queryKey: ["oncall"] });
    await queryClient.invalidateQueries({ queryKey: ["overrides"] });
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

  const deleteOverride = useMutation({
    mutationFn: ({ scheduleId, overrideId }: { scheduleId: string; overrideId: string }) =>
      apiJson<void>(`/api/v1/schedules/${scheduleId}/overrides/${overrideId}`, { method: "DELETE" }),
    onSuccess: invalidateSchedules,
  });

  return { createSchedule, updateSchedule, deleteSchedule, createOverride, updateOverride, deleteOverride };
}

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
