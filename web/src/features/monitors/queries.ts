import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiJson, type ListResponse } from "@/lib/api";
import type { Monitor, Probe, StatusPage } from "@/features/monitors/types";

export const monitorKeys = {
  all: ["monitors"] as const,
  probes: ["probes"] as const,
  pages: ["status-pages"] as const,
};

export function useMonitorsQuery(params: { status?: string; type?: string; service_id?: string }) {
  const search = new URLSearchParams({ page: "1", page_size: "100" });
  if (params.status) search.set("status", params.status);
  if (params.type) search.set("type", params.type);
  if (params.service_id) search.set("service_id", params.service_id);
  return useQuery({
    queryKey: [...monitorKeys.all, params],
    queryFn: () => apiJson<ListResponse<Monitor>>(`/api/v1/monitors?${search}`),
    refetchInterval: 10000,
  });
}

export function useMonitorQuery(id: string | null) {
  return useQuery({
    queryKey: [...monitorKeys.all, id],
    enabled: Boolean(id),
    queryFn: () => apiJson<Monitor>(`/api/v1/monitors/${id}`),
  });
}

export function useProbesQuery() {
  return useQuery({
    queryKey: monitorKeys.probes,
    queryFn: () => apiJson<ListResponse<Probe>>("/api/v1/probes?page_size=100"),
    refetchInterval: 10000,
  });
}

export function useStatusPagesQuery() {
  return useQuery({
    queryKey: monitorKeys.pages,
    queryFn: () => apiJson<ListResponse<StatusPage>>("/api/v1/status-pages?page_size=100"),
    refetchInterval: 15000,
  });
}

export function useMonitorMutations() {
  const client = useQueryClient();
  const invalidate = () => {
    void client.invalidateQueries({ queryKey: monitorKeys.all });
    void client.invalidateQueries({ queryKey: monitorKeys.probes });
    void client.invalidateQueries({ queryKey: monitorKeys.pages });
  };
  return {
    create: useMutation({
      mutationFn: (body: unknown) => apiJson<Monitor>("/api/v1/monitors", { method: "POST", body: JSON.stringify(body) }),
      onSuccess: invalidate,
    }),
    pause: useMutation({
      mutationFn: (id: string) => apiJson<Monitor>(`/api/v1/monitors/${id}/pause`, { method: "POST" }),
      onSuccess: invalidate,
    }),
    resume: useMutation({
      mutationFn: (id: string) => apiJson<Monitor>(`/api/v1/monitors/${id}/resume`, { method: "POST" }),
      onSuccess: invalidate,
    }),
    test: useMutation({
      mutationFn: (id: string) => apiJson<{ ok: boolean; error?: string }>(`/api/v1/monitors/${id}/test`, { method: "POST" }),
    }),
    preview: useMutation({
      mutationFn: (body: unknown) =>
        apiJson<{ ok: boolean; error?: string }>("/api/v1/monitors/preview-test", { method: "POST", body: JSON.stringify(body) }),
    }),
    createProbe: useMutation({
      mutationFn: (body: unknown) => apiJson<Probe>("/api/v1/probes", { method: "POST", body: JSON.stringify(body) }),
      onSuccess: invalidate,
    }),
    createPage: useMutation({
      mutationFn: (body: unknown) => apiJson<StatusPage>("/api/v1/status-pages", { method: "POST", body: JSON.stringify(body) }),
      onSuccess: invalidate,
    }),
    updatePage: useMutation({
      mutationFn: ({ id, body }: { id: string; body: unknown }) =>
        apiJson<StatusPage>(`/api/v1/status-pages/${id}`, { method: "PUT", body: JSON.stringify(body) }),
      onSuccess: invalidate,
    }),
  };
}
