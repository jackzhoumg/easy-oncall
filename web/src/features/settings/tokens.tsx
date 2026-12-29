import { useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { maskSuffix, useSettingsMutations, useTokensQuery, type TokenItem } from "@/features/settings/queries";

/**
 * 机器令牌面板。Terraform 和 Operator 用 Bearer 调管理 API。
 * 明文只在创建成功后显示一次，列表里只留末尾 4 位。
 */
export function TokensPanel() {
  const tokensQuery = useTokensQuery();
  const mutations = useSettingsMutations();
  const [name, setName] = useState("terraform");
  const [created, setCreated] = useState<string | null>(null);

  async function submit(event: FormEvent) {
    event.preventDefault();
    const row = await mutations.createToken.mutateAsync({ name: name.trim() });
    setCreated(row.token ?? null);
    setName("terraform");
  }

  const items = tokensQuery.data?.items ?? [];

  return (
    <div className="space-y-4">
      <div>
        <h2 className="text-base font-semibold">机器令牌</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          给 Terraform 和 Operator 用。请求头写成 <span className="font-data">Authorization: Bearer {"{token}"}</span>
          。明文只显示一次。
        </p>
      </div>
      {created ? (
        <div className="rounded-lg border border-border bg-muted/40 p-3">
          <p className="text-sm font-medium">令牌只显示这一次</p>
          <p className="mt-1 break-all font-data text-sm">{created}</p>
          <Button type="button" variant="outline" className="mt-2" onClick={() => setCreated(null)}>
            关闭令牌
          </Button>
        </div>
      ) : null}
      {tokensQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载令牌</p> : null}
      {tokensQuery.isError ? <StatusNotice title="令牌加载失败" nextStep="确认当前账号是管理员后重试。" /> : null}
      <ul className="space-y-2">
        {items.map((item) => (
          <TokenRow key={item.id} item={item} onDelete={() => mutations.deleteToken.mutate(item.id)} />
        ))}
      </ul>
      {items.length === 0 && !tokensQuery.isLoading ? (
        <p className="text-sm text-muted-foreground">还没有机器令牌。创建一个后，把明文配到 Terraform 或 Operator。</p>
      ) : null}
      <form className="grid gap-3 md:grid-cols-[1fr_auto]" onSubmit={submit}>
        <div className="space-y-1">
          <Label htmlFor="token-name">名称</Label>
          <Input id="token-name" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="flex items-end">
          <Button type="submit">创建令牌</Button>
        </div>
      </form>
      {mutations.createToken.isError ? <StatusNotice title="令牌创建失败" nextStep="填写名称后重试。" /> : null}
    </div>
  );
}

function TokenRow({ item, onDelete }: { item: TokenItem; onDelete: () => void }) {
  return (
    <li className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
      <div>
        <p className="text-sm font-medium">{item.name}</p>
        <p className="font-data text-xs text-muted-foreground">令牌 {maskSuffix(item.token_suffix)}</p>
      </div>
      <Button type="button" variant="outline" onClick={onDelete}>
        吊销
      </Button>
    </li>
  );
}
