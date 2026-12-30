import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  usePolicyOptionsQuery,
  useServiceDetailsQuery,
  useSettingsMutations,
  type ServiceDetail,
} from "@/features/settings/queries";
import { apiJson } from "@/lib/api";

type EscalationRule = {
  id?: string;
  policy_id: string;
  priority: number;
  match_severities: string[];
  match_labels: Array<{ key: string; op: string; value: string }>;
  hours_start?: string;
  hours_end?: string;
};

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

/**
 * 服务与路由。每个服务绑一条升级策略；聚合窗口把短时间内的同类告警合成一条故障；
 * 忽略标签让 fingerprint 计算时丢掉 pod、instance 这类高基数标签，达到降噪。
 */
export function ServicesPanel() {
  // React Query：服务详情和升级策略选项。保存成功后只 invalidate ["services"]。
  const servicesQuery = useServiceDetailsQuery();
  const policiesQuery = usePolicyOptionsQuery();
  const mutations = useSettingsMutations();
  const [editing, setEditing] = useState<ServiceDetail | null>(null);
  const [form, setForm] = useState({
    name: "",
    escalation_policy_id: "",
    aggregate_window_seconds: "300",
    ignore_labels: "",
  });
  const [ruleSeverity, setRuleSeverity] = useState("P1");
  const [rulePolicy, setRulePolicy] = useState("");
  const [ruleHoursStart, setRuleHoursStart] = useState("00:00");
  const [ruleHoursEnd, setRuleHoursEnd] = useState("08:00");
  const rulesQuery = useQuery({
    queryKey: ["escalation-rules", editing?.id],
    enabled: Boolean(editing?.id),
    queryFn: () => apiJson<{ items: EscalationRule[] }>(`/api/v1/services/${editing?.id}/escalation-rules`),
  });

  /** 把已有服务填进表单。ignore_labels 数组拼回逗号分隔字符串，方便输入框编辑。 */
  function fill(service: ServiceDetail) {
    setEditing(service);
    setForm({
      name: service.name,
      escalation_policy_id: service.escalation_policy_id,
      aggregate_window_seconds: String(service.aggregate_window_seconds),
      ignore_labels: (service.ignore_labels ?? []).join(","),
    });
  }

  /** 创建或更新服务。忽略标签按逗号拆开，空段丢掉。 */
  async function submit(event: FormEvent) {
    event.preventDefault();
    const body = {
      name: form.name.trim(),
      escalation_policy_id: form.escalation_policy_id,
      aggregate_window_seconds: Number(form.aggregate_window_seconds) || 300,
      ignore_labels: form.ignore_labels
        .split(",")
        .map((item) => item.trim())
        .filter(Boolean),
    };
    if (editing) {
      await mutations.updateService.mutateAsync({ id: editing.id, body });
    } else {
      await mutations.createService.mutateAsync(body);
    }
    setEditing(null);
    setForm({ name: "", escalation_policy_id: "", aggregate_window_seconds: "300", ignore_labels: "" });
  }

  const items = servicesQuery.data?.items ?? [];
  const policies = policiesQuery.data?.items ?? [];

  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-sm font-medium">服务与路由</h2>
        <p className="mt-1 text-sm text-muted-foreground">每个服务绑定一条升级策略。聚合窗口和忽略标签决定降噪方式。</p>
      </div>
      {servicesQuery.isError ? (
        <StatusNotice title="服务加载失败" nextStep="检查网络后重试，或确认服务接口可用。" />
      ) : null}
      {policiesQuery.isError ? (
        <StatusNotice title="升级策略加载失败" nextStep="先到排班页确认策略接口可用，再回来绑定服务。" />
      ) : null}
      {!servicesQuery.isLoading && !servicesQuery.isError && items.length === 0 ? (
        <StatusNotice title="还没有业务服务" nextStep="先创建升级策略，再添加服务。未匹配告警会进入 unrouted。" />
      ) : null}
      {/* 服务列表：展示聚合窗口和绑定的策略名，方便核对路由是否配对。 */}
      {items.length > 0 ? (
        <ul className="divide-y divide-border surface">
          {items.map((item) => (
            <li key={item.id} className="group flex min-h-[52px] flex-wrap items-center justify-between gap-2 px-5 py-3 text-sm">
              <div>
                <p className="font-medium">{item.name}</p>
                <p className="font-data text-xs text-muted-foreground">
                  窗口 {item.aggregate_window_seconds} 秒 · 策略 {policies.find((policy) => policy.id === item.escalation_policy_id)?.name ?? item.escalation_policy_id}
                </p>
              </div>
              <div className="flex gap-1 opacity-100 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100">
                <Button type="button" variant="ghost" size="sm" onClick={() => fill(item)}>
                  编辑
                </Button>
                {/* unrouted 是系统兜底服务，不能删。 */}
                {item.name !== "unrouted" ? (
                  <Button type="button" variant="ghost" size="sm" onClick={() => void mutations.deleteService.mutateAsync(item.id)}>
                    删除
                  </Button>
                ) : null}
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {/* 服务表单：策略决定通知谁；聚合窗口和忽略标签决定同类告警如何合成一条故障。 */}
      <form className="grid gap-3 surface p-4 md:grid-cols-2" onSubmit={(event) => void submit(event)}>
        <div className="space-y-1">
          <Label htmlFor="service-name">名称</Label>
          <Input id="service-name" value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required />
        </div>
        <label className="space-y-1 text-sm">
          升级策略
          <select
            className={selectClass}
            value={form.escalation_policy_id}
            onChange={(event) => setForm({ ...form, escalation_policy_id: event.target.value })}
            required
          >
            <option value="">选择策略</option>
            {policies.map((policy) => (
              <option key={policy.id} value={policy.id}>
                {policy.name}
              </option>
            ))}
          </select>
        </label>
        <div className="space-y-1">
          <Label htmlFor="aggregate-window">聚合窗口秒</Label>
          <Input
            id="aggregate-window"
            className="font-data"
            type="number"
            value={form.aggregate_window_seconds}
            onChange={(event) => setForm({ ...form, aggregate_window_seconds: event.target.value })}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="ignore-labels">忽略标签</Label>
          <Input
            id="ignore-labels"
            value={form.ignore_labels}
            onChange={(event) => setForm({ ...form, ignore_labels: event.target.value })}
            placeholder="pod,instance"
          />
        </div>
        <div className="flex gap-2 md:col-span-2">
          <Button type="submit">{editing ? "保存服务" : "添加服务"}</Button>
          {editing ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setEditing(null);
                setForm({ name: "", escalation_policy_id: "", aggregate_window_seconds: "300", ignore_labels: "" });
              }}
            >
              取消编辑
            </Button>
          ) : null}
        </div>
      </form>
      {mutations.createService.isError || mutations.updateService.isError || mutations.deleteService.isError ? (
        <StatusNotice title="服务保存失败" nextStep="检查策略绑定后重试。仍有故障或接入的服务不能删除。" />
      ) : null}
      {editing ? (
        <section className="space-y-3 surface p-4">
          <h3 className="text-sm font-medium">按级别和时段匹配升级策略</h3>
          <p className="text-sm text-muted-foreground">未命中规则时仍走服务上绑定的默认策略。编辑服务后可在这里追加规则。</p>
          {(rulesQuery.data?.items ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">还没有匹配规则。</p>
          ) : (
            <ul className="divide-y divide-border">
              {(rulesQuery.data?.items ?? []).map((rule) => (
                <li key={rule.id ?? `${rule.policy_id}-${rule.priority}`} className="px-3 py-2 text-sm">
                  {(rule.match_severities ?? []).join(",") || "全部级别"} · {rule.hours_start || "全天"}–{rule.hours_end || "全天"} ·{" "}
                  {policies.find((policy) => policy.id === rule.policy_id)?.name ?? rule.policy_id}
                </li>
              ))}
            </ul>
          )}
          <div className="grid gap-3 md:grid-cols-4">
            <label className="space-y-1 text-sm">
              匹配级别
              <select className={selectClass} value={ruleSeverity} onChange={(event) => setRuleSeverity(event.target.value)}>
                <option value="P1">P1</option>
                <option value="P2">P2</option>
                <option value="P3">P3</option>
              </select>
            </label>
            <label className="space-y-1 text-sm">
              匹配策略
              <select className={selectClass} value={rulePolicy} onChange={(event) => setRulePolicy(event.target.value)}>
                <option value="">选择策略</option>
                {policies.map((policy) => (
                  <option key={policy.id} value={policy.id}>
                    {policy.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="space-y-1 text-sm">
              开始时刻
              <Input value={ruleHoursStart} onChange={(event) => setRuleHoursStart(event.target.value)} />
            </label>
            <label className="space-y-1 text-sm">
              结束时刻
              <Input value={ruleHoursEnd} onChange={(event) => setRuleHoursEnd(event.target.value)} />
            </label>
          </div>
          <Button
            type="button"
            disabled={!rulePolicy}
            onClick={() => {
              if (!editing || !rulePolicy) return;
              const items = [
                ...(rulesQuery.data?.items ?? []).map((rule, index) => ({
                  policy_id: rule.policy_id,
                  priority: rule.priority ?? index,
                  match_severities: rule.match_severities ?? [],
                  match_labels: rule.match_labels ?? [],
                  hours_start: rule.hours_start ?? "",
                  hours_end: rule.hours_end ?? "",
                })),
                {
                  policy_id: rulePolicy,
                  priority: (rulesQuery.data?.items ?? []).length,
                  match_severities: [ruleSeverity],
                  match_labels: [],
                  hours_start: ruleHoursStart,
                  hours_end: ruleHoursEnd,
                },
              ];
              void apiJson(`/api/v1/services/${editing.id}/escalation-rules`, {
                method: "PUT",
                body: JSON.stringify({ items }),
              }).then(() => rulesQuery.refetch());
            }}
          >
            添加匹配规则
          </Button>
        </section>
      ) : null}
    </section>
  );
}
