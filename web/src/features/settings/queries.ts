import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiJson, type ListResponse } from "@/lib/api";

export type IntegrationItem = {
  id: string;
  name: string;
  type: "webhook" | "alertmanager" | string;
  key?: string;
  key_suffix: string;
  default_service_id?: string;
  enabled: boolean;
};

export type ChannelItem = {
  id: string;
  name: string;
  type: "wecom_bot" | "wecom_app" | "feishu_bot" | "feishu_app" | string;
  secret_suffix: string;
  enabled: boolean;
};

export type CallbackSettings = {
  platform_token: string;
  wecom_callback_path: string;
  feishu_callback_path: string;
};

export type ServiceDetail = {
  id: string;
  name: string;
  escalation_policy_id: string;
  aggregate_window_seconds: number;
  ignore_labels: string[];
};

export type UserDetail = {
  id: string;
  username: string;
  role: string;
  display_name: string;
  wecom_userid?: string;
  feishu_open_id?: string;
  phone?: string;
};

export type SilenceItem = {
  id: string;
  service_id?: string;
  matchers: Record<string, string>;
  starts_at: string;
  ends_at: string;
  created_by: string;
  comment: string;
};

export type PolicyOption = {
  id: string;
  name: string;
};

export function maskSuffix(suffix?: string) {
  if (!suffix) return "••••";
  return `••••${suffix}`;
}

export function useIntegrationsQuery() {
  return useQuery({
    queryKey: ["integrations"],
    queryFn: () => apiJson<ListResponse<IntegrationItem>>("/api/v1/integrations?page=1&page_size=100"),
  });
}

export function useChannelsQuery() {
  return useQuery({
    queryKey: ["channels"],
    queryFn: () => apiJson<ListResponse<ChannelItem>>("/api/v1/channels?page=1&page_size=100"),
  });
}

export function useCallbackSettingsQuery() {
  return useQuery({
    queryKey: ["settings", "callback"],
    queryFn: () => apiJson<CallbackSettings>("/api/v1/settings/callback"),
  });
}

export function useServiceDetailsQuery() {
  return useQuery({
    queryKey: ["services"],
    queryFn: () => apiJson<ListResponse<ServiceDetail>>("/api/v1/services?page=1&page_size=100"),
  });
}

export function useUserDetailsQuery() {
  return useQuery({
    queryKey: ["users"],
    queryFn: () => apiJson<ListResponse<UserDetail>>("/api/v1/users?page=1&page_size=100"),
  });
}

export function useSilencesQuery() {
  return useQuery({
    queryKey: ["silences"],
    queryFn: () => apiJson<ListResponse<SilenceItem>>("/api/v1/silences?page=1&page_size=100"),
  });
}

export function usePolicyOptionsQuery() {
  return useQuery({
    queryKey: ["escalation-policies"],
    queryFn: () => apiJson<ListResponse<PolicyOption>>("/api/v1/escalation-policies?page=1&page_size=100"),
  });
}

export function useSettingsMutations() {
  const queryClient = useQueryClient();

  const createIntegration = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<IntegrationItem>("/api/v1/integrations", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["integrations"] }),
  });
  const updateIntegration = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<IntegrationItem>(`/api/v1/integrations/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["integrations"] }),
  });
  const deleteIntegration = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/integrations/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["integrations"] }),
  });

  const createChannel = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<ChannelItem>("/api/v1/channels", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["channels"] }),
  });
  const updateChannel = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<ChannelItem>(`/api/v1/channels/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["channels"] }),
  });
  const deleteChannel = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/channels/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["channels"] }),
  });
  const testChannel = useMutation({
    mutationFn: (id: string) =>
      apiJson<{ ok: boolean; error?: string }>(`/api/v1/channels/${id}/test`, {
        method: "POST",
        body: JSON.stringify({}),
      }),
  });

  const createService = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<ServiceDetail>("/api/v1/services", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["services"] }),
  });
  const updateService = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<ServiceDetail>(`/api/v1/services/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["services"] }),
  });
  const deleteService = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/services/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["services"] }),
  });

  const createUser = useMutation({
    mutationFn: (body: unknown) => apiJson<UserDetail>("/api/v1/users", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["users"] }),
  });
  const updateUser = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<UserDetail>(`/api/v1/users/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["users"] }),
  });

  const createSilence = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<SilenceItem>("/api/v1/silences", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["silences"] }),
  });
  const updateSilence = useMutation({
    mutationFn: ({ id, body }: { id: string; body: unknown }) =>
      apiJson<SilenceItem>(`/api/v1/silences/${id}`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["silences"] }),
  });
  const deleteSilence = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/silences/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["silences"] }),
  });

  return {
    createIntegration,
    updateIntegration,
    deleteIntegration,
    createChannel,
    updateChannel,
    deleteChannel,
    testChannel,
    createService,
    updateService,
    deleteService,
    createUser,
    updateUser,
    createSilence,
    updateSilence,
    deleteSilence,
  };
}
