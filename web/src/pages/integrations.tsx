import { useMemo, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router";
import { emptyCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ChannelsPanel } from "@/features/settings/channels";
import {
  maskSuffix,
  useIntegrationsQuery,
  useServiceDetailsQuery,
  useSettingsMutations,
  type IntegrationItem,
} from "@/features/settings/queries";
import { useLocale } from "@/lib/i18n";
import { formatShanghai } from "@/lib/time";

const catalog = [
  { source: "alertmanager", title: "Alertmanager", hint: "Prometheus / Alertmanager 直接推送" },
  { source: "nightingale", title: "夜莺", hint: "夜莺告警回调" },
  { source: "zabbix", title: "Zabbix", hint: "Zabbix webhook 媒介" },
  { source: "webhook", title: "通用 Webhook", hint: "自定义 JSON 告警" },
] as const;

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

function sourceLabel(item: IntegrationItem) {
  const source = item.source || item.type;
  return catalog.find((entry) => entry.source === source)?.title ?? source;
}

/** 超过一天没有新事件时，列表要能看出来源可能已经断了。 */
function eventHint(item: IntegrationItem) {
  if (item.waiting_first_event) return { text: "等待第一条事件", tone: "text-p2" };
  if (!item.last_event_at) return { text: "还没有事件", tone: "text-muted-foreground" };
  const ageMs = Date.now() - new Date(item.last_event_at).getTime();
  const staleAfterMs = (item.no_event_after_seconds && item.no_event_after_seconds > 0
    ? item.no_event_after_seconds
    : 24 * 60 * 60) * 1000;
  if (ageMs > staleAfterMs) {
    return { text: `最近事件 ${formatShanghai(item.last_event_at)} · 已超过预期窗口`, tone: "text-p2" };
  }
  return { text: `最近事件 ${formatShanghai(item.last_event_at)}`, tone: "text-muted-foreground" };
}

export function IntegrationsPage({ isAdmin }: { isAdmin: boolean }) {
  const { t } = useLocale();
  const navigate = useNavigate();
  const integrationsQuery = useIntegrationsQuery();
  const servicesQuery = useServiceDetailsQuery();
  const mutations = useSettingsMutations();
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const [form, setForm] = useState({ name: "", source: "alertmanager", default_service_id: "" });

  const items = integrationsQuery.data?.items ?? [];
  const servicesById = useMemo(() => {
    const map = new Map<string, string>();
    for (const service of servicesQuery.data?.items ?? []) {
      map.set(service.id, service.name);
    }
    return map;
  }, [servicesQuery.data]);
  const filtered = useMemo(() => {
    return items.filter((item) => {
      const text = `${item.name} ${item.source ?? item.type}`.toLowerCase();
      return text.includes(query.trim().toLowerCase());
    });
  }, [items, query]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    const created = await mutations.createIntegration.mutateAsync({
      name: form.name.trim(),
      source: form.source,
      type: form.source === "alertmanager" ? "alertmanager" : "webhook",
      default_service_id: form.default_service_id || undefined,
    });
    setForm({ name: "", source: "alertmanager", default_service_id: "" });
    setCreating(false);
    // 密钥只在创建响应里出现一次，带到详情页给管理员复制推送地址。
    navigate(`/integrations/${created.id}`, { state: { createdKey: created.key } });
  }

  return (
    <section className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-lg font-medium tracking-tight">{t("integrationsTitle")}</h1>
          <p className="mt-1 max-w-2xl text-[13px] text-muted-foreground">{t("integrationsLead")}</p>
        </div>
        <Input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder="搜索已接入的集成"
          className="max-w-xs"
        />
      </div>

      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
        {catalog.map((item) => (
          <button
            key={item.source}
            type="button"
            className="surface px-4 py-3 text-left hover:border-white/15 hover:bg-white/[0.03]"
            onClick={() => {
              setForm((current) => ({ ...current, source: item.source }));
              setCreating(true);
            }}
          >
            <p className="text-sm font-medium">{item.title}</p>
            <p className="mt-1 text-xs text-muted-foreground">{item.hint}</p>
          </button>
        ))}
      </div>

      <section className="space-y-3">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-sm font-medium">已接入的告警源</h2>
          {isAdmin ? (
            <Button type="button" variant="ghost" size="sm" onClick={() => setCreating((current) => !current)}>
              {creating ? "收起" : "新建集成"}
            </Button>
          ) : null}
        </div>
        {integrationsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载集成</p> : null}
        {integrationsQuery.isError ? <StatusNotice title="集成加载失败" nextStep="检查网络后重试。" /> : null}
        {!integrationsQuery.isLoading && filtered.length === 0 ? (
          <StatusNotice title="还没有告警源" nextStep={emptyCopy.settings} />
        ) : null}
        <ul className="divide-y divide-border surface">
          {filtered.map((item) => {
            const hint = eventHint(item);
            const serviceName = item.default_service_id ? servicesById.get(item.default_service_id) : undefined;
            return (
              <li key={item.id} className="group flex min-h-[52px] flex-wrap items-center justify-between gap-3 px-5 py-3">
                <div className="min-w-0">
                  <Link className="text-[13px] font-medium hover:underline" to={`/integrations/${item.id}`}>
                    {item.name}
                  </Link>
                  <span className="ml-2 text-xs text-muted-foreground">{item.enabled ? "启用" : "停用"}</span>
                  <p className="mt-0.5 truncate text-xs text-muted-foreground">
                    {sourceLabel(item)} · 密钥 {maskSuffix(item.key_suffix)}
                    {serviceName ? ` · 默认服务 ${serviceName}` : " · 未指定默认服务"}
                    {" · "}
                    <span className={hint.tone}>{hint.text}</span>
                  </p>
                </div>
                <div className="flex gap-1 opacity-100 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100">
                  <Button type="button" variant="ghost" size="sm" asChild>
                    <Link to={`/integrations/${item.id}`}>打开</Link>
                  </Button>
                  {isAdmin ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => void mutations.updateIntegration.mutateAsync({ id: item.id, body: { enabled: !item.enabled } })}
                    >
                      {item.enabled ? "停用" : "启用"}
                    </Button>
                  ) : null}
                </div>
              </li>
            );
          })}
        </ul>
      </section>

      {isAdmin && creating ? (
        <form className="grid gap-4 surface p-5 md:grid-cols-3" onSubmit={(event) => void submit(event)}>
          <div className="space-y-1">
            <Label htmlFor="integration-name">名称</Label>
            <Input id="integration-name" value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required />
          </div>
          <label className="space-y-1 text-sm">
            类型
            <select className={selectClass} value={form.source} onChange={(event) => setForm({ ...form, source: event.target.value })}>
              {catalog.map((item) => (
                <option key={item.source} value={item.source}>
                  {item.title}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1 text-sm">
            默认服务
            <select
              className={selectClass}
              value={form.default_service_id}
              onChange={(event) => setForm({ ...form, default_service_id: event.target.value })}
            >
              <option value="">不指定</option>
              {(servicesQuery.data?.items ?? []).map((service) => (
                <option key={service.id} value={service.id}>
                  {service.name}
                </option>
              ))}
            </select>
          </label>
          <div className="md:col-span-3">
            <Button type="submit">创建集成</Button>
          </div>
        </form>
      ) : null}

      <ChannelsPanel isAdmin={isAdmin} />
    </section>
  );
}
