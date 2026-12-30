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

/** 值班台关心的未关闭状态。Resolved 不在这里，关闭后应从待办消失。 */
export const OPEN_INCIDENT_STATUSES = ["Triggered", "Acknowledged", "Snoozed", "Suppressed"] as const;
const OPEN_INCIDENT_PAGE_SIZE = 100;
/** 故障列表轮询间隔。值班场景需要较快看到新告警，所以用 refetchInterval 而不是只靠窗口聚焦刷新。 */
export const INCIDENT_REFETCH_INTERVAL_MS = 5000;

/**
 * React Query 缓存键。all 是前缀，invalidateQueries({ queryKey: incidentKeys.all })
 * 会让列表、未关闭集合、详情一起失效并重新拉取。
 */
export const incidentKeys = {
  all: ["incidents"] as const,
  list: (params: Record<string, string | number | undefined>) => ["incidents", "list", params] as const,
  detail: (id: string) => ["incidents", "detail", id] as const,
};

/** 故障列表查询参数。这些字段会进入 queryKey，换筛选或翻页会命中另一份缓存。 */
export type IncidentListParams = {
  page?: number;
  page_size?: number;
  service_id?: string;
  severity?: string;
  status?: string;
  scope?: string;
  q?: string;
  created_from?: string;
  created_to?: string;
};

/** 把列表筛选编成查询串。空筛选不写入，避免 queryKey 和 URL 出现无意义的空参数。 */
function toSearch(params: IncidentListParams) {
  const search = new URLSearchParams();
  search.set("page", String(params.page ?? 1));
  search.set("page_size", String(params.page_size ?? 20));
  if (params.service_id) search.set("service_id", params.service_id);
  if (params.severity) search.set("severity", params.severity);
  if (params.status) search.set("status", params.status);
  if (params.scope) search.set("scope", params.scope);
  if (params.q) search.set("q", params.q);
  if (params.created_from) search.set("created_from", params.created_from);
  if (params.created_to) search.set("created_to", params.created_to);
  return search.toString();
}

/** 当前登录用户。值班台用它判断“我的待办”，排班页用 role 判断是否管理员。 */
export function useMeQuery() {
  return useQuery({
    queryKey: ["me"],
    queryFn: () => apiJson<SessionUser>("/api/v1/me"),
  });
}

/** 用户目录。和设置页、排班页共用 ["users"] 缓存键，改用户后各页能一起刷新。 */
export function useUsersQuery() {
  return useQuery({
    queryKey: ["users"],
    queryFn: () => apiJson<ListResponse<DirectoryUser>>("/api/v1/users?page=1&page_size=100"),
  });
}

/** 服务列表。故障页筛选用，统计页也用同一缓存。 */
export function useServicesQuery() {
  return useQuery({
    queryKey: ["services"],
    queryFn: () => apiJson<ListResponse<ServiceItem>>("/api/v1/services?page=1&page_size=100"),
  });
}

/** 排班摘要列表。值班台用来并行查每张表的当前值班人。 */
export function useSchedulesQuery() {
  return useQuery({
    queryKey: ["schedules"],
    queryFn: () => apiJson<ListResponse<ScheduleItem>>("/api/v1/schedules?page=1&page_size=100"),
  });
}

/** 单张排班的当前值班人。没有 scheduleId 时不发请求。 */
export function useOnCallQuery(scheduleId: string | undefined) {
  return useQuery({
    queryKey: ["oncall", scheduleId],
    enabled: Boolean(scheduleId),
    queryFn: () => apiJson<{ user_id: string }>(`/api/v1/schedules/${scheduleId}/oncall`),
  });
}

/** 分页故障列表。筛选条件进 queryKey，换页或换筛选会命中不同缓存。 */
export function useIncidentsQuery(params: IncidentListParams) {
  return useQuery({
    queryKey: incidentKeys.list(params),
    queryFn: () => apiJson<ListResponse<Incident>>(`/api/v1/incidents?${toSearch(params)}`),
    refetchInterval: INCIDENT_REFETCH_INTERVAL_MS,
  });
}

/** 按单一状态翻页拉全量。值班台不能只看第一页，否则后面的未认领故障会漏掉。 */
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

/** 并行拉取各未关闭状态，再用 Map 按 id 去重，防止同一故障出现在多个状态结果里。 */
export async function fetchOpenIncidents(): Promise<Incident[]> {
  const groups = await Promise.all(OPEN_INCIDENT_STATUSES.map((status) => fetchIncidentsByStatus(status)));
  const byId = new Map<string, Incident>();
  for (const item of groups.flat()) {
    byId.set(item.id, item);
  }
  return [...byId.values()];
}

/** 值班台未关闭故障。refetchInterval 轮询，新告警进来后不必手动刷新。 */
export function useOpenIncidentsQuery() {
  return useQuery({
    queryKey: [...incidentKeys.all, "open"],
    queryFn: fetchOpenIncidents,
    refetchInterval: INCIDENT_REFETCH_INTERVAL_MS,
  });
}

/** 详情查询。没有 id 时 enabled: false，避免抽屉关闭后仍打 /incidents/。 */
export function useIncidentDetailQuery(id: string | null) {
  return useQuery({
    queryKey: incidentKeys.detail(id ?? ""),
    enabled: Boolean(id),
    queryFn: () => apiJson<IncidentDetail>(`/api/v1/incidents/${id}`),
  });
}

/** 故障动作统一 POST。body 里带 version，后端用它做乐观并发控制。 */
async function postAction(path: string, body: unknown) {
  return apiJson<Incident>(path, {
    method: "POST",
    body: JSON.stringify(body),
  });
}

/**
 * 故障写操作。成功后 invalidate 缓存，等服务端确认再刷新列表。
 * 这里没有做乐观更新（先改 UI 再等接口），因为认领/关闭失败时回滚成本更高，值班台更需要看到真实状态。
 * 每个动作都带 version，后端用它做乐观并发控制。
 */
export function useIncidentMutations() {
  const queryClient = useQueryClient();

  /** 写成功后让故障相关缓存失效。列表、未关闭集合、详情会重新拉取真实状态。 */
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
