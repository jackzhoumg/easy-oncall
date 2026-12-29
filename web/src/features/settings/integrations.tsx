import { useState, type FormEvent } from "react";
import { emptyCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  maskSuffix,
  useIntegrationsQuery,
  useServiceDetailsQuery,
  useSettingsMutations,
  type IntegrationItem,
} from "@/features/settings/queries";

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

/**
 * 告警接入面板。创建成功后把一次性密钥交给父组件展示，列表里只显示末尾 4 位。
 */
export function IntegrationsPanel({
  createdKey,
  onCreatedKey,
  onDismissCreatedKey,
}: {
  createdKey: string | null;
  onCreatedKey: (key: string | null) => void;
  onDismissCreatedKey: () => void;
}) {
  // React Query：接入列表和服务选项。创建成功后把一次性 key 交给父页面展示。
  const integrationsQuery = useIntegrationsQuery();
  const servicesQuery = useServiceDetailsQuery();
  const mutations = useSettingsMutations();
  const [form, setForm] = useState({
    name: "",
    type: "webhook",
    default_service_id: "",
  });

  /** 创建接入。完整 key 只在这次响应里出现，立刻交给 onCreatedKey。 */
  async function submit(event: FormEvent) {
    event.preventDefault();
    const created = await mutations.createIntegration.mutateAsync({
      name: form.name.trim(),
      type: form.type,
      default_service_id: form.default_service_id || undefined,
    });
    onCreatedKey(created.key ?? null);
    setForm({ name: "", type: "webhook", default_service_id: "" });
  }

  const items = integrationsQuery.data?.items ?? [];

  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">接入</h2>
        <p className="mt-1 text-sm text-muted-foreground">接入配置以桌面为主。列表只显示密钥末尾 4 位。</p>
        <p className="mt-1 text-sm text-muted-foreground">
          Alertmanager 接入地址：<span className="font-data">POST /api/v1/integrations/{"{key}"}/alertmanager</span>
          。通用 Webhook：<span className="font-data">POST /api/v1/integrations/{"{key}"}/webhook</span>
          。创建接入后，一次性密钥只在下方提示里显示一次，请立刻复制到告警源。
        </p>
      </div>

      {integrationsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载接入配置</p> : null}
      {integrationsQuery.isError ? (
        <StatusNotice title="接入加载失败" nextStep="检查网络后重试，或确认接入接口可用。" />
      ) : null}
      {!integrationsQuery.isLoading && !integrationsQuery.isError && items.length === 0 ? (
        <StatusNotice title="空列表" nextStep={emptyCopy.settings} />
      ) : null}

      {/* 一次性密钥提示：关掉后页面再也拿不到完整 key，只能看到末尾 4 位。 */}
      {createdKey ? (
        <div className="border border-signal bg-card px-4 py-3">
          <p className="text-sm font-medium">接入密钥只显示这一次</p>
          <p className="mt-1 font-data text-sm break-all">{createdKey}</p>
          <p className="mt-1 text-sm text-muted-foreground">
            请立即复制到告警源。之后页面只显示末尾 4 位。Alertmanager 请 POST 到
            <span className="font-data"> /api/v1/integrations/{createdKey}/alertmanager</span>。
          </p>
          <Button type="button" variant="outline" className="mt-2" onClick={onDismissCreatedKey}>
            关闭密钥
          </Button>
        </div>
      ) : null}

      {/* 接入列表：可启停或删除。已有告警的接入删除会失败，页面用 StatusNotice 提示。 */}
      {items.length > 0 ? (
        <ul className="divide-y divide-border rounded-md border border-border bg-card">
          {items.map((item) => (
            <IntegrationRow
              key={item.id}
              item={item}
              services={servicesQuery.data?.items ?? []}
              onToggle={() =>
                void mutations.updateIntegration.mutateAsync({ id: item.id, body: { enabled: !item.enabled } })
              }
              onDelete={() => void mutations.deleteIntegration.mutateAsync(item.id)}
            />
          ))}
        </ul>
      ) : null}

      {/* 新建接入：Alertmanager 和通用 Webhook 走不同路径，默认服务用于匹配不到路由时的兜底。 */}
      <form className="grid gap-3 rounded-md border border-border bg-card p-4 md:grid-cols-3" onSubmit={(event) => void submit(event)}>
        <div className="space-y-1">
          <Label htmlFor="integration-name">名称</Label>
          <Input
            id="integration-name"
            value={form.name}
            onChange={(event) => setForm({ ...form, name: event.target.value })}
            required
          />
        </div>
        <label className="space-y-1 text-sm">
          类型
          <select className={selectClass} value={form.type} onChange={(event) => setForm({ ...form, type: event.target.value })}>
            <option value="webhook">Webhook</option>
            <option value="alertmanager">Alertmanager</option>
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
          <Button type="submit">添加接入</Button>
        </div>
      </form>
      {mutations.createIntegration.isError || mutations.updateIntegration.isError || mutations.deleteIntegration.isError ? (
        <StatusNotice title="接入保存失败" nextStep="检查名称和默认服务后重试。已有告警的接入不能删除。" />
      ) : null}
    </section>
  );
}

/** 单条接入。密钥用 maskSuffix 脱敏，避免完整 key 出现在列表。 */
function IntegrationRow({
  item,
  services,
  onToggle,
  onDelete,
}: {
  item: IntegrationItem;
  services: { id: string; name: string }[];
  onToggle: () => void;
  onDelete: () => void;
}) {
  const serviceName = services.find((service) => service.id === item.default_service_id)?.name;
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
      <div>
        <p className="font-medium">
          {item.name}
          <span className="ml-2 text-xs text-muted-foreground">{item.enabled ? "启用" : "停用"}</span>
        </p>
        <p className="font-data text-xs text-muted-foreground">
          {item.type} · 密钥 {maskSuffix(item.key_suffix)}
          {serviceName ? ` · ${serviceName}` : ""}
        </p>
      </div>
      <div className="flex gap-2">
        <Button type="button" variant="outline" onClick={onToggle}>
          {item.enabled ? "停用" : "启用"}
        </Button>
        <Button type="button" variant="destructive" onClick={onDelete}>
          删除
        </Button>
      </div>
    </li>
  );
}
