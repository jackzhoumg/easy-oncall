import { useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useServiceDetailsQuery, useSettingsMutations, useSilencesQuery, type SilenceItem } from "@/features/settings/queries";
import { formatShanghai, fromShanghaiInput, toShanghaiInput } from "@/lib/time";

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

/** 把多行 key=value 解析成 matcher 对象。没有等号或 key 为空的行直接跳过。 */
function parseMatchers(raw: string) {
  const matchers: Record<string, string> = {};
  for (const line of raw.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const index = trimmed.indexOf("=");
    if (index <= 0) continue;
    matchers[trimmed.slice(0, index).trim()] = trimmed.slice(index + 1).trim();
  }
  return matchers;
}

/** 把 matcher 对象还原成多行 key=value，填回编辑表单。 */
function formatMatchers(matchers: Record<string, string>) {
  return Object.entries(matchers)
    .map(([key, value]) => `${key}=${value}`)
    .join("\n");
}

/** 默认静默窗口：从现在起 1 小时，时间按 Asia/Shanghai 填进 datetime-local。 */
function defaultSilenceForm() {
  return {
    service_id: "",
    matchers: "",
    starts_at: toShanghaiInput(new Date().toISOString()),
    ends_at: toShanghaiInput(new Date(Date.now() + 60 * 60 * 1000).toISOString()),
    comment: "",
  };
}

/**
 * 静默规则面板。类似 Alertmanager silence：按服务、标签、时间窗口抑制告警，命中后故障记为已抑制且不通知。
 */
export function SilencesPanel() {
  // React Query：静默列表和服务选项。保存成功后 invalidate ["silences"]。
  const silencesQuery = useSilencesQuery();
  const servicesQuery = useServiceDetailsQuery();
  const mutations = useSettingsMutations();
  const [editing, setEditing] = useState<SilenceItem | null>(null);
  const [form, setForm] = useState(defaultSilenceForm);

  /** 清空静默表单，时间窗口重新按“现在起 1 小时、Asia/Shanghai”填。 */
  function resetForm() {
    setEditing(null);
    setForm(defaultSilenceForm());
  }

  /** 把已有静默填进表单。UTC 时间转成上海本地 datetime-local。 */
  function fill(item: SilenceItem) {
    setEditing(item);
    setForm({
      service_id: item.service_id ?? "",
      matchers: formatMatchers(item.matchers ?? {}),
      starts_at: toShanghaiInput(item.starts_at),
      ends_at: toShanghaiInput(item.ends_at),
      comment: item.comment,
    });
  }

  /** 创建或更新静默。matchers 从多行文本解析；时间从上海本地转 UTC ISO。 */
  async function submit(event: FormEvent) {
    event.preventDefault();
    const body = {
      service_id: form.service_id || undefined,
      matchers: parseMatchers(form.matchers),
      starts_at: fromShanghaiInput(form.starts_at),
      ends_at: fromShanghaiInput(form.ends_at),
      comment: form.comment,
    };
    if (editing) {
      await mutations.updateSilence.mutateAsync({ id: editing.id, body });
    } else {
      await mutations.createSilence.mutateAsync(body);
    }
    resetForm();
  }

  const items = silencesQuery.data?.items ?? [];

  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">静默</h2>
        <p className="mt-1 text-sm text-muted-foreground">按服务、标签和时间窗口静默。命中后故障记为已抑制，不通知。</p>
      </div>
      {silencesQuery.isError ? <StatusNotice title="静默加载失败" nextStep="检查网络后重试，或确认静默接口可用。" /> : null}
      {!silencesQuery.isLoading && !silencesQuery.isError && items.length === 0 ? (
        <StatusNotice title="还没有静默规则" nextStep="维护窗口开始前创建静默，结束后规则会自动解除。" />
      ) : null}
      {/* 静默列表：时间用 formatShanghai 展示，和表单的 Asia/Shanghai 约定一致。 */}
      {items.length > 0 ? (
        <ul className="divide-y divide-border rounded-md border border-border bg-card">
          {items.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
              <div>
                <p>{item.comment || "未填写说明"}</p>
                <p className="font-data text-xs text-muted-foreground">
                  {formatShanghai(item.starts_at)} – {formatShanghai(item.ends_at)}
                </p>
              </div>
              <div className="flex gap-2">
                <Button type="button" variant="outline" onClick={() => fill(item)}>
                  编辑
                </Button>
                <Button type="button" variant="destructive" onClick={() => void mutations.deleteSilence.mutateAsync(item.id)}>
                  删除
                </Button>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {/* 静默表单：服务可空表示全部服务；matchers 每行一个 key=value。 */}
      <form className="space-y-3 rounded-md border border-border bg-card p-4" onSubmit={(event) => void submit(event)}>
        <label className="space-y-1 text-sm">
          服务
          <select
            className={selectClass}
            value={form.service_id}
            onChange={(event) => setForm({ ...form, service_id: event.target.value })}
          >
            <option value="">全部服务</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
        </label>
        <div className="space-y-1">
          <Label htmlFor="silence-matchers">匹配标签</Label>
          <Textarea
            id="silence-matchers"
            value={form.matchers}
            onChange={(event) => setForm({ ...form, matchers: event.target.value })}
            placeholder={"alertname=HighError\nseverity=P1"}
          />
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          <div className="space-y-1">
            <Label htmlFor="silence-start">开始</Label>
            <Input
              id="silence-start"
              className="font-data"
              type="datetime-local"
              value={form.starts_at}
              onChange={(event) => setForm({ ...form, starts_at: event.target.value })}
              required
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="silence-end">结束</Label>
            <Input
              id="silence-end"
              className="font-data"
              type="datetime-local"
              value={form.ends_at}
              onChange={(event) => setForm({ ...form, ends_at: event.target.value })}
              required
            />
          </div>
        </div>
        <div className="space-y-1">
          <Label htmlFor="silence-comment">说明</Label>
          <Input
            id="silence-comment"
            value={form.comment}
            onChange={(event) => setForm({ ...form, comment: event.target.value })}
          />
        </div>
        <div className="flex gap-2">
          <Button type="submit">{editing ? "保存静默" : "创建静默"}</Button>
          {editing ? (
            <Button type="button" variant="outline" onClick={resetForm}>
              取消编辑
            </Button>
          ) : null}
        </div>
      </form>
      {mutations.createSilence.isError || mutations.updateSilence.isError || mutations.deleteSilence.isError ? (
        <StatusNotice title="静默保存失败" nextStep="检查时间窗口和匹配标签后重试。" />
      ) : null}
    </section>
  );
}
