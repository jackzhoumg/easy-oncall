import { useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useInhibitionsQuery, useSettingsMutations } from "@/features/settings/queries";

/** 把多行 key=value 解析成 matcher。没有等号的行跳过。 */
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

/**
 * 抑制规则面板。源故障还在处理中时，盖住目标告警。
 * equal_labels 用来限定“同一实例/同一节点”，避免一个服务故障把别的服务也静音。
 */
export function InhibitionsPanel() {
  const query = useInhibitionsQuery();
  const mutations = useSettingsMutations();
  const [name, setName] = useState("");
  const [source, setSource] = useState("alertname=NodeDown");
  const [target, setTarget] = useState("alertname=InstanceDown");
  const [equal, setEqual] = useState("instance");

  async function submit(event: FormEvent) {
    event.preventDefault();
    await mutations.createInhibition.mutateAsync({
      name,
      source_matchers: parseMatchers(source),
      target_matchers: parseMatchers(target),
      equal_labels: equal
        .split(",")
        .map((item) => item.trim())
        .filter(Boolean),
      enabled: true,
    });
    setName("");
  }

  const items = query.data?.items ?? [];
  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">抑制</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          源故障仍打开时，匹配的目标告警记为已抑制，不通知。适合“节点宕机时不再通知该节点上的实例告警”。
        </p>
      </div>
      {query.isError ? <StatusNotice title="抑制规则加载失败" nextStep="检查网络后重试。" /> : null}
      {!query.isLoading && !query.isError && items.length === 0 ? (
        <StatusNotice title="还没有抑制规则" nextStep="先写源匹配和目标匹配，再填写两边必须相等的标签。" />
      ) : null}
      {items.length > 0 ? (
        <ul className="divide-y divide-border rounded-md border border-border bg-card">
          {items.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
              <div>
                <p>{item.name}</p>
                <p className="font-data text-xs text-muted-foreground">
                  相等标签 {item.equal_labels.length ? item.equal_labels.join(", ") : "无"}
                </p>
              </div>
              <Button type="button" variant="destructive" onClick={() => void mutations.deleteInhibition.mutateAsync(item.id)}>
                删除
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <form className="space-y-3 rounded-md border border-border bg-card p-4" onSubmit={(event) => void submit(event)}>
        <div className="space-y-1">
          <Label htmlFor="inhibit-name">名称</Label>
          <Input id="inhibit-name" value={name} onChange={(event) => setName(event.target.value)} required />
        </div>
        <div className="space-y-1">
          <Label htmlFor="inhibit-source">源匹配</Label>
          <Textarea id="inhibit-source" value={source} onChange={(event) => setSource(event.target.value)} />
        </div>
        <div className="space-y-1">
          <Label htmlFor="inhibit-target">目标匹配</Label>
          <Textarea id="inhibit-target" value={target} onChange={(event) => setTarget(event.target.value)} />
        </div>
        <div className="space-y-1">
          <Label htmlFor="inhibit-equal">相等标签</Label>
          <Input id="inhibit-equal" value={equal} onChange={(event) => setEqual(event.target.value)} placeholder="instance,node" />
        </div>
        <Button type="submit">创建抑制规则</Button>
      </form>
      {mutations.createInhibition.isError || mutations.deleteInhibition.isError ? (
        <StatusNotice title="抑制规则保存失败" nextStep="检查名称是否重复，以及匹配标签是否写成 key=value。" />
      ) : null}
    </section>
  );
}
