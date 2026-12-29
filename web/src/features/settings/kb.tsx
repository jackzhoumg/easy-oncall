import { useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useKBArticlesQuery, useServiceDetailsQuery, useSettingsMutations } from "@/features/settings/queries";

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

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

/** 知识库面板。文章会在故障抽屉里按服务和标签推荐，帮助值班人先看处理步骤。 */
export function KBPanel() {
  const query = useKBArticlesQuery();
  const servicesQuery = useServiceDetailsQuery();
  const mutations = useSettingsMutations();
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [serviceId, setServiceId] = useState("");
  const [matchers, setMatchers] = useState("alertname=");

  async function submit(event: FormEvent) {
    event.preventDefault();
    await mutations.createKB.mutateAsync({
      title,
      body,
      service_id: serviceId || undefined,
      matchers: parseMatchers(matchers),
    });
    setTitle("");
    setBody("");
  }

  const items = query.data?.items ?? [];
  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">知识库</h2>
        <p className="mt-1 text-sm text-muted-foreground">按服务和告警标签匹配。打开故障时，匹配的文章会出现在“推荐处理”。</p>
      </div>
      {query.isError ? <StatusNotice title="知识库加载失败" nextStep="检查网络后重试。" /> : null}
      {!query.isLoading && !query.isError && items.length === 0 ? (
        <StatusNotice title="还没有文章" nextStep="先写标题和处理步骤，再用 alertname= 限定适用的告警。" />
      ) : null}
      {items.length > 0 ? (
        <ul className="divide-y divide-border rounded-md border border-border bg-card">
          {items.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
              <div>
                <p>{item.title}</p>
                <p className="text-xs text-muted-foreground">{item.body}</p>
              </div>
              <Button type="button" variant="destructive" onClick={() => void mutations.deleteKB.mutateAsync(item.id)}>
                删除
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <form className="space-y-3 rounded-md border border-border bg-card p-4" onSubmit={(event) => void submit(event)}>
        <div className="space-y-1">
          <Label htmlFor="kb-title">标题</Label>
          <Input id="kb-title" value={title} onChange={(event) => setTitle(event.target.value)} required />
        </div>
        <div className="space-y-1">
          <Label htmlFor="kb-body">处理步骤</Label>
          <Textarea id="kb-body" value={body} onChange={(event) => setBody(event.target.value)} required />
        </div>
        <label className="space-y-1 text-sm">
          服务
          <select className={selectClass} value={serviceId} onChange={(event) => setServiceId(event.target.value)}>
            <option value="">全部服务</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
        </label>
        <div className="space-y-1">
          <Label htmlFor="kb-matchers">匹配标签</Label>
          <Textarea id="kb-matchers" value={matchers} onChange={(event) => setMatchers(event.target.value)} />
        </div>
        <Button type="submit">保存文章</Button>
      </form>
      {mutations.createKB.isError || mutations.deleteKB.isError ? (
        <StatusNotice title="知识库保存失败" nextStep="检查标题和步骤是否已填写。" />
      ) : null}
    </section>
  );
}
