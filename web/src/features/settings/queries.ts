import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiJson, type ListResponse } from "@/lib/api";

/** 告警接入。key 只在创建响应里出现一次，列表里只有 key_suffix。 */
export type IntegrationMatcher = {
  key: string;
  op: string;
  value: string;
};

export type IntegrationRoute = {
  id?: string;
  priority: number;
  matchers: IntegrationMatcher[];
  service_id: string;
};

export type IntegrationItem = {
  id: string;
  name: string;
  type: "webhook" | "alertmanager" | string;
  source?: string;
  key?: string;
  key_suffix: string;
  default_service_id?: string;
  enabled: boolean;
  last_event_at?: string;
  first_event_at?: string;
  no_event_after_seconds?: number;
  extra_labels?: Record<string, string>;
  field_mapping?: Record<string, string>;
  drop_matchers?: IntegrationMatcher[];
  routes?: IntegrationRoute[];
  ingest_path?: string;
  waiting_first_event?: boolean;
};

/** 通知渠道。secret_suffix 是脱敏后的末尾几位，完整密钥不会出现在列表接口。 */
export type ChannelItem = {
  id: string;
  name: string;
  type: "wecom_bot" | "wecom_app" | "feishu_bot" | "feishu_app" | string;
  secret_suffix: string;
  enabled: boolean;
};

/** IM 回调配置。platform_token 必须拼进回调 URL，否则平台校验会失败。 */
export type CallbackSettings = {
  platform_token: string;
  wecom_callback_path: string;
  feishu_callback_path: string;
};

/** 机器令牌。token 只在创建响应里出现一次，列表里只有 token_suffix。 */
export type TokenItem = {
  id: string;
  name: string;
  token?: string;
  token_suffix: string;
  created_at: string;
};

/** 业务服务。aggregate_window 是告警聚合窗口，ignore_labels 用来降噪。 */
export type ServiceDetail = {
  id: string;
  name: string;
  escalation_policy_id: string;
  aggregate_window_seconds: number;
  ignore_labels: string[];
};

/** 设置页用户详情。含 IM 绑定字段，故障页的 DirectoryUser 没有这些。 */
export type UserDetail = {
  id: string;
  username: string;
  role: string;
  display_name: string;
  wecom_userid?: string;
  feishu_open_id?: string;
  phone?: string;
  email?: string;
};

/** OIDC 单点登录配置。client_secret 只写不读，列表接口只告诉前端是否已经保存过。 */
export type OIDCSettings = {
  enabled: boolean;
  issuer: string;
  client_id: string;
  client_secret_set: boolean;
  email_claim: string;
  username_claim: string;
  phone_claim: string;
  subject_claim: string;
  scopes: string[];
  auto_create: boolean;
  force_sso: boolean;
  sync_roles: boolean;
  role_claim: string;
  default_roles: string[];
  sync_teams: boolean;
  team_claim: string;
  default_team_ids: string[];
  redirect_url: string;
};

/** 抑制规则：源故障仍打开时，盖住匹配的目标告警。equal_labels 要求两边标签值相同。 */
export type InhibitionItem = {
  id: string;
  name: string;
  source_matchers: Record<string, string>;
  target_matchers: Record<string, string>;
  equal_labels: string[];
  enabled: boolean;
};

/** 知识库文章。故障详情按服务和 matchers 推荐匹配的文章。 */
export type KBArticle = {
  id: string;
  title: string;
  body: string;
  service_id?: string;
  matchers: Record<string, string>;
};

/** 静默规则：命中 matchers 且落在时间窗口内的告警会被抑制，不通知。 */
export type SilenceItem = {
  id: string;
  service_id?: string;
  matchers: Record<string, string>;
  starts_at: string;
  ends_at: string;
  created_by: string;
  comment: string;
};

/** 升级策略下拉选项。服务表单只需要 id 和名称。 */
export type PolicyOption = {
  id: string;
  name: string;
};

/** 密钥只展示末尾几位，避免完整 secret 出现在设置列表里。 */
export function maskSuffix(suffix?: string) {
  if (!suffix) return "••••";
  return `••••${suffix}`;
}

/** 告警接入列表。React Query 缓存键 ["integrations"]。 */
export function useIntegrationsQuery() {
  return useQuery({
    queryKey: ["integrations"],
    queryFn: () => apiJson<ListResponse<IntegrationItem>>("/api/v1/integrations?page=1&page_size=100"),
  });
}

/** 通知渠道列表。排班页选渠道时也用 ["channels"] 这份缓存。 */
export function useChannelsQuery() {
  return useQuery({
    queryKey: ["channels"],
    queryFn: () => apiJson<ListResponse<ChannelItem>>("/api/v1/channels?page=1&page_size=100"),
  });
}

/** IM 回调地址。管理员把完整 URL 配到企微/飞书后台，才能收到认领按钮。 */
export function useCallbackSettingsQuery(enabled = true) {
  return useQuery({
    queryKey: ["settings", "callback"],
    queryFn: () => apiJson<CallbackSettings>("/api/v1/settings/callback"),
    enabled,
  });
}

/** 服务详情。和故障页共用 ["services"]，改服务后筛选下拉也会更新。 */
export function useServiceDetailsQuery() {
  return useQuery({
    queryKey: ["services"],
    queryFn: () => apiJson<ListResponse<ServiceDetail>>("/api/v1/services?page=1&page_size=100"),
  });
}

/** OIDC 配置。回调地址由当前访问域名拼出，方便填到身份源。 */
export function useOIDCSettingsQuery() {
  return useQuery({
    queryKey: ["settings", "oidc"],
    queryFn: () => apiJson<OIDCSettings>("/api/v1/settings/oidc"),
  });
}

/** 用户详情。和故障页共用 ["users"] 缓存键。 */
export function useUserDetailsQuery() {
  return useQuery({
    queryKey: ["users"],
    queryFn: () => apiJson<ListResponse<UserDetail>>("/api/v1/users?page=1&page_size=100"),
  });
}

/** 抑制规则列表。 */
export function useInhibitionsQuery() {
  return useQuery({
    queryKey: ["inhibition-rules"],
    queryFn: () => apiJson<ListResponse<InhibitionItem>>("/api/v1/inhibition-rules?page=1&page_size=100"),
  });
}

/** 知识库文章列表。 */
export function useKBArticlesQuery() {
  return useQuery({
    queryKey: ["kb-articles"],
    queryFn: () => apiJson<ListResponse<KBArticle>>("/api/v1/kb-articles?page=1&page_size=100"),
  });
}

/** 静默规则列表。 */
export function useSilencesQuery() {
  return useQuery({
    queryKey: ["silences"],
    queryFn: () => apiJson<ListResponse<SilenceItem>>("/api/v1/silences?page=1&page_size=100"),
  });
}

/** 当前管理员的机器令牌列表。 */
export function useTokensQuery() {
  return useQuery({
    queryKey: ["tokens"],
    queryFn: () => apiJson<{ items: TokenItem[] }>("/api/v1/tokens"),
  });
}

/** 升级策略选项。和排班页共用 ["escalation-policies"]。 */
export function usePolicyOptionsQuery() {
  return useQuery({
    queryKey: ["escalation-policies"],
    queryFn: () => apiJson<ListResponse<PolicyOption>>("/api/v1/escalation-policies?page=1&page_size=100"),
  });
}

/**
 * 设置页写操作。每类资源成功后只 invalidate 自己的 queryKey，
 * 这样改渠道不会把用户列表也重新拉一遍。测试通知不改列表，所以不失效缓存。
 */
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
  /** 接入测试走管理员接口，不依赖创建时那一次明文密钥。成功后刷新列表上的最近事件。 */
  const testIntegration = useMutation({
    mutationFn: (id: string) =>
      apiJson<{ ok: boolean; error?: string; accepted?: number }>(`/api/v1/integrations/${id}/test`, {
        method: "POST",
        body: JSON.stringify({}),
      }),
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
  /** 测试通知不改渠道列表，所以成功后不 invalidate。结果由面板自己展示。 */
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
  const saveOIDC = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<OIDCSettings>("/api/v1/settings/oidc", { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["settings", "oidc"] }),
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

  const createInhibition = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<InhibitionItem>("/api/v1/inhibition-rules", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["inhibition-rules"] }),
  });
  const deleteInhibition = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/inhibition-rules/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["inhibition-rules"] }),
  });

  const createKB = useMutation({
    mutationFn: (body: unknown) =>
      apiJson<KBArticle>("/api/v1/kb-articles", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["kb-articles"] }),
  });
  const deleteKB = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/kb-articles/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["kb-articles"] }),
  });

  const createToken = useMutation({
    mutationFn: (body: unknown) => apiJson<TokenItem>("/api/v1/tokens", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["tokens"] }),
  });
  const deleteToken = useMutation({
    mutationFn: (id: string) => apiJson<void>(`/api/v1/tokens/${id}`, { method: "DELETE" }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["tokens"] }),
  });

  return {
    createIntegration,
    updateIntegration,
    deleteIntegration,
    testIntegration,
    createChannel,
    updateChannel,
    deleteChannel,
    testChannel,
    createService,
    updateService,
    deleteService,
    createUser,
    updateUser,
    saveOIDC,
    createSilence,
    updateSilence,
    deleteSilence,
    createInhibition,
    deleteInhibition,
    createKB,
    deleteKB,
    createToken,
    deleteToken,
  };
}
