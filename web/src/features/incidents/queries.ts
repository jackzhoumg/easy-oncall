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

export const OPEN_INCIDENT_STATUSES = ["Triggered", "Acknowledged", "Snoozed", "Suppressed"] as const;
const OPEN_INCIDENT_PAGE_SIZE = 100;
export const INCIDENT_REFETCH_INTERVAL_MS = 5000;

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
    refetchInterval: INCIDENT_REFETCH_INTERVAL_MS,
  });
}

async function fetchIncidentsByStatus(status: string): Promise<Incident[]> {
  const items: Incident[] = [];
  let page = 1;
  while (true) {
    const result = await apiJson<ListResponse<Incident>>(
      `/api/v1/incidents?${toSearch({ page, page_size: OPEN_INCIDENT_PAGE_SIZE, status })}`,
    );
    items.push(...result.items.filter((item) => item.status === status));
    const pageSize = result.page_size || OPEN_INCIDENT_PAGE_SIZE;
    if (result.items.length === 0 || page * pageSize >= result.total) break;
    page += 1;
  }
  return items;
}

export async function fetchOpenIncidents(): Promise<Incident[]> {
  const groups = await Promise.all(OPEN_INCIDENT_STATUSES.map((status) => fetchIncidentsByStatus(status)));
  const byId = new Map<string, Incident>();
  for (const item of groups.flat()) {
    byId.set(item.id, item);
  }
  return [...byId.values()];
}

export function useOpenIncidentsQuery() {
  return useQuery({
    queryKey: [...incidentKeys.all, "open"],
    queryFn: fetchOpenIncidents,
    refetchInterval: INCIDENT_REFETCH_INTERVAL_MS,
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

  const unack = useMutation({
    mutationFn: (incident: Incident) =>
      postAction(`/api/v1/incidents/${incident.id}/unack`, { version: incidentVersion(incident) }),
    onSuccess: (_data, incident) => invalidate(incident.id),
  });

  const create = useMutation({
    mutationFn: (body: { service_id: string; title: string; severity: string; idempotency_key: string }) =>
      apiJson<Incident>("/api/v1/incidents", {
        method: "POST",
        headers: { "Idempotency-Key": body.idempotency_key },
        body: JSON.stringify(body),
      }),
    onSuccess: () => invalidate(),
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
    mutationFn: ({
      incident,
      assignee_id,
      schedule_id,
    }: {
      incident: Incident;
      assignee_id?: string;
      schedule_id?: string;
    }) =>
      postAction(`/api/v1/incidents/${incident.id}/reassign`, {
        version: incidentVersion(incident),
        assignee_id,
        schedule_id,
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

  return { ack, unack, create, resolve, snooze, reassign, comment, invalidate };
}
