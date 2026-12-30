import { useEffect, useState, type FormEvent } from "react";
import { Link, useLocation, useParams } from "react-router";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  maskSuffix,
  useServiceDetailsQuery,
  useSettingsMutations,
  type IntegrationItem,
  type IntegrationMatcher,
} from "@/features/settings/queries";
import { apiJson } from "@/lib/api";
import { formatShanghai } from "@/lib/time";
import { useQuery } from "@tanstack/react-query";

const catalogTitle: Record<string, string> = {
  alertmanager: "Alertmanager",
  nightingale: "夜莺",
  zabbix: "Zabbix",
  webhook: "通用 Webhook",
};

function curlExample(item: IntegrationItem, keyHint: string) {
  const origin = window.location.origin;
  const path = item.ingest_path || (item.type === "alertmanager" ? "/api/v1/alertmanager" : "/api/v1/webhook");
  const body =
    item.source === "nightingale"
      ? `{"rule_name":"demo","severity":1,"is_recovered":false,"tags_map":{"service":"payment"}}`
      : item.source === "zabbix"
        ? `{"alert_subject":"demo","event_nseverity":"4","event_value":"1","event_id":"1"}`
        : item.type === "alertmanager"
          ? `{"alerts":[{"status":"firing","labels":{"alertname":"Demo","severity":"critical","service":"payment"}}]}`
          : `{"title":"demo","severity":"P2","status":"firing","service":"payment"}`;
  return `curl -X POST '${origin}${path}' \\\n  -H 'Authorization: Bearer ${keyHint}' \\\n  -H 'Content-Type: application/json' \\\n  -d '${body}'`;
}

export function IntegrationDetailPage({ isAdmin }: { isAdmin: boolean }) {
  const { id } = useParams();
  const location = useLocation();
  const createdKey = (location.state as { createdKey?: string } | null)?.createdKey;
  const servicesQuery = useServiceDetailsQuery();
  const mutations = useSettingsMutations();
  const detailQuery = useQuery({
    queryKey: ["integrations", id],
    enabled: Boolean(id),
    queryFn: () => apiJson<IntegrationItem>(`/api/v1/integrations/${id}`),
  });
  const item = detailQuery.data;
  const [dropKey, setDropKey] = useState("");
  const [dropValue, setDropValue] = useState("");
  const [routeService, setRouteService] = useState("");
  const [routeKey, setRouteKey] = useState("");
  const [routeValue, setRouteValue] = useState("");
  const [extraKey, setExtraKey] = useState("");
  const [extraValue, setExtraValue] = useState("");
  const [noEvent, setNoEvent] = useState("0");
  const [mapFrom, setMapFrom] = useState("");
  const [mapTo, setMapTo] = useState("");
  const [testResult, setTestResult] = useState<{ ok: boolean; error?: string } | null>(null);

  useEffect(() => {
    if (!item) return;
    const drop = item.drop_matchers?.[0];
    setDropKey(drop?.key ?? "");
    setDropValue(drop?.value ?? "");
    const extra = Object.entries(item.extra_labels ?? {})[0];
    setExtraKey(extra?.[0] ?? "");
    setExtraValue(extra?.[1] ?? "");
    const mapping = Object.entries(item.field_mapping ?? {})[0];
    setMapFrom(mapping?.[0] ?? "");
    setMapTo(mapping?.[1] ?? "");
    setNoEvent(String(item.no_event_after_seconds ?? 0));
  }, [item]);

  if (!id) return <StatusNotice title="找不到这条集成" nextStep="回到集成中心重新打开。" />;
  if (detailQuery.isLoading) return <p className="text-sm text-muted-foreground">正在加载集成详情</p>;
  if (detailQuery.isError || !item) return <StatusNotice title="集成加载失败" nextStep="回到集成中心刷新后再试。" />;

  const ingestURL = `${window.location.origin}${item.ingest_path || "/api/v1/webhook"}`;
  const sourceName = catalogTitle[item.source || item.type] ?? item.source ?? item.type;
  const serviceName = (servicesQuery.data?.items ?? []).find((service) => service.id === item.default_service_id)?.name;
  const keyHint = createdKey ?? `<密钥末尾${item.key_suffix}>`;
  const checklist = [
    { done: true, label: "已创建集成并保存密钥" },
    { done: Boolean(item.last_event_at), label: "已收到第一条事件" },
    { done: Boolean(item.default_service_id || (item.routes && item.routes.length > 0)), label: "已配置默认服务或路由规则" },
  ];

  async function savePipeline(event: FormEvent) {
    event.preventDefault();
    if (!item) return;
    const drop: IntegrationMatcher[] = dropKey && dropValue ? [{ key: dropKey, op: "eq", value: dropValue }] : [];
    const extra: Record<string, string> = {};
    if (extraKey && extraValue) extra[extraKey] = extraValue;
    const routes = [...(item.routes ?? [])];
    if (routeService && routeKey && routeValue) {
      routes.push({ priority: routes.length, matchers: [{ key: routeKey, op: "eq", value: routeValue }], service_id: routeService });
    }
    const mapping: Record<string, string> = {};
    if (mapFrom && mapTo) mapping[mapFrom] = mapTo;
    await mutations.updateIntegration.mutateAsync({
      id: item.id,
      body: {
        no_event_after_seconds: Number(noEvent) || 0,
        extra_labels: extra,
        field_mapping: mapping,
        drop_matchers: drop,
        routes,
      },
    });
    await detailQuery.refetch();
  }

  async function sendTestEvent() {
    if (!item) return;
    setTestResult(null);
    try {
      const result = await mutations.testIntegration.mutateAsync(item.id);
      if (result.ok) {
        setTestResult({ ok: true });
        await detailQuery.refetch();
        return;
      }
      setTestResult({ ok: false, error: result.error || "测试事件没有被接受" });
    } catch {
      setTestResult({ ok: false, error: "请求失败" });
    }
  }

  return (
    <section className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <p className="text-xs text-muted-foreground">
            <Link className="underline" to="/integrations">
              集成中心
            </Link>
            {" / 详情"}
          </p>
          <h1 className="mt-1 text-lg font-medium tracking-tight">{item.name}</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            {sourceName} · 密钥 {maskSuffix(item.key_suffix)} · {item.enabled ? "启用" : "停用"}
            {serviceName ? ` · 默认服务 ${serviceName}` : ""}
          </p>
        </div>
        <Button type="button" variant="outline" asChild>
          <Link to="/integrations">返回集成中心</Link>
        </Button>
      </div>

      {createdKey ? (
        <div className="surface px-5 py-4">
          <p className="text-sm font-medium">接入密钥只显示这一次</p>
          <p className="mt-1 font-data text-sm break-all">{createdKey}</p>
          <p className="mt-2 text-xs text-muted-foreground">先复制密钥和推送地址，配到监控系统后再发测试事件。</p>
        </div>
      ) : null}

      {testResult ? (
        testResult.ok ? (
          <StatusNotice title="测试事件已接收" nextStep="打开故障页或值班台，确认这条接入测试已经进来。" />
        ) : (
          <StatusNotice title="测试事件失败" nextStep={`${testResult.error ?? "集成没有接受这条事件"}。检查启用状态和丢弃规则后重试。`} />
        )
      ) : null}

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.2fr)_minmax(18rem,0.8fr)]">
        <div className="space-y-4">
          <section className="surface p-4">
            <h2 className="text-sm font-medium">推送地址</h2>
            <p className="mt-2 font-data text-sm break-all">{ingestURL}</p>
            <p className="mt-2 text-xs text-muted-foreground">请求头使用 Authorization: Bearer 加创建时保存的密钥。列表现在只显示末尾 4 位。</p>
            <pre className="mt-3 overflow-x-auto rounded-md bg-muted p-3 font-data text-xs">{curlExample(item, keyHint)}</pre>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button type="button" variant="outline" onClick={() => void navigator.clipboard.writeText(ingestURL)}>
                复制推送地址
              </Button>
              {createdKey ? (
                <Button type="button" variant="outline" onClick={() => void navigator.clipboard.writeText(createdKey)}>
                  复制密钥
                </Button>
              ) : null}
              <Button
                type="button"
                variant="outline"
                onClick={() => void navigator.clipboard.writeText(curlExample(item, keyHint))}
              >
                复制 curl
              </Button>
              {isAdmin ? (
                <Button type="button" onClick={() => void sendTestEvent()}>
                  发送测试事件
                </Button>
              ) : null}
            </div>
          </section>

          {isAdmin ? (
            <form className="space-y-3 surface p-4" onSubmit={(event) => void savePipeline(event)}>
              <h2 className="text-sm font-medium">过滤、增强和路由</h2>
              <p className="text-xs text-muted-foreground">空着保存表示不启用对应规则。不要预填示例标签，避免误丢线上告警。</p>
              <div className="grid gap-3 md:grid-cols-2">
                <label className="space-y-1 text-sm">
                  丢弃标签
                  <Input value={dropKey} onChange={(event) => setDropKey(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  丢弃值
                  <Input value={dropValue} onChange={(event) => setDropValue(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  增强标签
                  <Input value={extraKey} onChange={(event) => setExtraKey(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  增强值
                  <Input value={extraValue} onChange={(event) => setExtraValue(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  路由标签
                  <Input value={routeKey} onChange={(event) => setRouteKey(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  路由值
                  <Input value={routeValue} onChange={(event) => setRouteValue(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  路由到服务
                  <select
                    className="h-8 w-full rounded-lg border border-input bg-background px-2 text-sm"
                    value={routeService}
                    onChange={(event) => setRouteService(event.target.value)}
                  >
                    <option value="">不新增路由</option>
                    {(servicesQuery.data?.items ?? []).map((service) => (
                      <option key={service.id} value={service.id}>
                        {service.name}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="space-y-1 text-sm">
                  字段映射来源
                  <Input value={mapFrom} onChange={(event) => setMapFrom(event.target.value)} />
                </label>
                <label className="space-y-1 text-sm">
                  映射到标准字段
                  <Input value={mapTo} onChange={(event) => setMapTo(event.target.value)} placeholder="title / severity / status" />
                </label>
                <div className="space-y-1">
                  <Label htmlFor="no-event">无事件告警（秒，0 为关闭）</Label>
                  <Input id="no-event" value={noEvent} onChange={(event) => setNoEvent(event.target.value)} />
                </div>
              </div>
              <Button type="submit">保存处理规则</Button>
            </form>
          ) : null}
        </div>

        <aside className="space-y-4">
          <section className="surface p-4">
            <h2 className="text-sm font-medium">接入清单</h2>
            <ul className="mt-3 space-y-2 text-sm">
              {checklist.map((step) => (
                <li key={step.label} className={step.done ? "text-foreground" : "text-muted-foreground"}>
                  {step.done ? "已完成" : "待完成"} · {step.label}
                </li>
              ))}
            </ul>
            <p className="mt-3 text-xs text-muted-foreground">
              最近事件：{item.last_event_at ? formatShanghai(item.last_event_at) : "还没有收到"}
            </p>
          </section>
          <section className="surface p-4 text-sm">
            <h2 className="text-sm font-medium">当前规则</h2>
            <p className="mt-2 text-muted-foreground">增强标签 {Object.keys(item.extra_labels ?? {}).length} 条</p>
            <p className="text-muted-foreground">丢弃规则 {(item.drop_matchers ?? []).length} 条</p>
            <p className="text-muted-foreground">路由规则 {(item.routes ?? []).length} 条</p>
            <p className="text-muted-foreground">字段映射 {Object.keys(item.field_mapping ?? {}).length} 条</p>
          </section>
        </aside>
      </div>
    </section>
  );
}
