import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiJson, type ListResponse } from "@/lib/api";
import type { SessionUser } from "@/lib/session";
import type {
  DirectoryUser,
  Incident,
  IncidentDetail,
  ScheduleItem,
  ServiceItem,
} from "@/features/incidents/types";
import { incidentVersion } from "@/features/incidents/types";

export const incidentKeys = {
  all: ["incidents"] as const,
  list: (params: Record<string, string | number | undefined>) => ["incidents", "list", params] as const,
  detail: (id: string) => ["incidents", "detail", id] as const,
};

export type IncidentListParams = {
  page?: number;
  page_size?: number;
  service_id?: string;
  severity?: string;
  status?: string;
};

function toSearch(params: IncidentListParams) {
  const search = new URLSearchParams();
  search.set("page", String(params.page ?? 1));
  search.set("page_size", String(params.page_size ?? 20));
  if (params.service_id) search.set("service_id", params.service_id);
  if (params.severity) search.set("severity", params.severity);
  if (params.status) search.set("status", params.status);
  return search.toString();
}

export function useMeQuery() {
  return useQuery({
    queryKey: ["me"],
    queryFn: () => apiJson<SessionUser>("/api/v1/me"),
  });
}

export function useUsersQuery() {
  return useQuery({
    queryKey: ["users"],
    queryFn: () => apiJson<ListResponse<DirectoryUser>>("/api/v1/users?page=1&page_size=100"),
  });
}

export function useServicesQuery() {
  return useQuery({
    queryKey: ["services"],
    queryFn: () => apiJson<ListResponse<ServiceItem>>("/api/v1/services?page=1&page_size=100"),
  });
}

export function useSchedulesQuery() {
  return useQuery({
    queryKey: ["schedules"],
    queryFn: () => apiJson<ListResponse<ScheduleItem>>("/api/v1/schedules?page=1&page_size=100"),
  });
}

export function useOnCallQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["oncall", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () => apiJson<{ user_id: string }>(`/api/v1/schedules/${scheduleId}/oncall`),
  });
}

export function useIncidentsQuery(params: IncidentListParams) {
  return useQuery({
    queryKey: incidentKeys.list(params),
    queryFn: () => apiJson<ListResponse<Incident>>(`/api/v1/incidents?${toSearch(params)}`),
  });
}

export function useIncidentDetailQuery(id: string | null) {
  return useQuery({
    queryKey: incidentKeys.detail(id ?? ""),
    enabled: Boolean(id),
    queryFn: () => apiJson<IncidentDetail>(`/api/v1/incidents/${id}`),
  });
}

async function postAction(path: string, body: unknown) {
  return apiJson<Incident>(path, {
    method: "POST",
    body: JSON.stringify(body),
  });
}

export function useIncidentMutations() {
  const queryClient = useQueryClient();

  async function invalidate(id?: string) {
    await queryClient.invalidateQueries({ queryKey: incidentKeys.all });
    if (id) {
      await queryClient.invalidateQueries({ queryKey: incidentKeys.detail(id) });
    }
  }

  const ack = useMutation({
    mutationFn: (incident: Incident) =>
      postAction(`/api/v1/incidents/${incident.id}/ack`, { version: incidentVersion(incident) }),
    onSuccess: (_data, incident) => invalidate(incident.id),
  });

  const resolve = useMutation({
    mutationFn: (incident: Incident) =>
      postAction(`/api/v1/incidents/${incident.id}/resolve`, { version: incidentVersion(incident) }),
    onSuccess: (_data, incident) => invalidate(incident.id),
  });

  const snooze = useMutation({
    mutationFn: ({ incident, duration_minutes }: { incident: Incident; duration_minutes: number }) =>
      postAction(`/api/v1/incidents/${incident.id}/snooze`, {
        version: incidentVersion(incident),
        duration_minutes,
      }),
    onSuccess: (_data, vars) => invalidate(vars.incident.id),
  });

  const reassign = useMutation({
    mutationFn: ({ incident, assignee_id }: { incident: Incident; assignee_id: string }) =>
      postAction(`/api/v1/incidents/${incident.id}/reassign`, {
        version: incidentVersion(incident),
        assignee_id,
      }),
    onSuccess: (_data, vars) => invalidate(vars.incident.id),
  });

  const comment = useMutation({
    mutationFn: ({ id, body }: { id: string; body: string }) =>
      apiJson(`/api/v1/incidents/${id}/comments`, {
        method: "POST",
        body: JSON.stringify({ body }),
      }),
    onSuccess: (_data, vars) => invalidate(vars.id),
  });

  return { ack, resolve, snooze, reassign, comment, invalidate };
}
