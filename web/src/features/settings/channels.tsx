import { useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  maskSuffix,
  useCallbackSettingsQuery,
  useChannelsQuery,
  useSettingsMutations,
  type ChannelItem,
} from "@/features/settings/queries";

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

/** 渠道类型枚举翻成页面文案。列表里不要直接露出 wecom_bot 这种内部值。 */
function channelTypeLabel(type: string) {
  if (type === "wecom_bot") return "企业微信群机器人";
  if (type === "wecom_app") return "企业微信应用";
  if (type === "feishu_bot") return "飞书群机器人";
  if (type === "feishu_app") return "飞书应用";
  return type;
}

/** 新建渠道的空表单。切换类型时仍保留其它字段，但提交时后端只认当前类型需要的密钥。 */
const emptyForm = {
  name: "",
  type: "wecom_bot",
  webhook_url: "",
  secret: "",
  corp_id: "",
  agent_id: "",
  token: "",
  encoding_aes_key: "",
  app_id: "",
  app_secret: "",
  verification_token: "",
  encrypt_key: "",
};

/**
 * 通知渠道面板。群机器人走 Webhook，应用渠道要配回调密钥，才能接收认领按钮。
 * 测试通知单独展示成功/失败，方便管理员确认渠道真的能发出去。
 */
export function ChannelsPanel({ isAdmin }: { isAdmin: boolean }) {
  // React Query：渠道列表和 IM 回调地址。测试通知不改列表，所以不 invalidate。
  const channelsQuery = useChannelsQuery();
  const callbackQuery = useCallbackSettingsQuery(isAdmin);
  const mutations = useSettingsMutations();
  const [form, setForm] = useState(emptyForm);
  const [creating, setCreating] = useState(false);
  const [testResult, setTestResult] = useState<{ id: string; ok: boolean; error?: string } | null>(null);

  /** 创建通知渠道。成功后清空表单，密钥不会再完整显示在列表里。 */
  async function submit(event: FormEvent) {
    event.preventDefault();
    await mutations.createChannel.mutateAsync({
      name: form.name.trim(),
      type: form.type,
      webhook_url: form.webhook_url,
      secret: form.secret,
      corp_id: form.corp_id,
      agent_id: form.agent_id,
      token: form.token,
      encoding_aes_key: form.encoding_aes_key,
      app_id: form.app_id,
      app_secret: form.app_secret,
      verification_token: form.verification_token,
      encrypt_key: form.encrypt_key,
    });
    setForm(emptyForm);
    setCreating(false);
  }

  /** 发一条测试通知。成功/失败都写到 testResult，方便管理员确认渠道真的能发出去。 */
  async function testChannel(channel: ChannelItem) {
    setTestResult(null);
    try {
      const result = await mutations.testChannel.mutateAsync(channel.id);
      if (result.ok) {
        setTestResult({ id: channel.id, ok: true });
        return;
      }
      setTestResult({ id: channel.id, ok: false, error: result.error || "渠道返回失败" });
    } catch {
      setTestResult({ id: channel.id, ok: false, error: "请求失败" });
    }
  }

  const items = channelsQuery.data?.items ?? [];

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
        <h2 className="text-sm font-medium">通知渠道</h2>
        <p className="mt-1 text-[13px] text-muted-foreground">测试通知会给出明确成功或失败。密钥只显示末尾 4 位。</p>
        {isAdmin && callbackQuery.isLoading ? <p className="mt-1 text-sm text-muted-foreground">正在加载回调地址</p> : null}
        {isAdmin && callbackQuery.isError ? (
          <StatusNotice title="回调地址加载失败" nextStep="确认当前账号是管理员后重试，或调用 GET /api/v1/settings/callback。" />
        ) : null}
        {/* 应用渠道要配回调，IM 上的认领按钮才能打回本系统。platform_token 必须带上。 */}
        {isAdmin && callbackQuery.data ? (
          <details className="mt-2">
            <summary className="cursor-pointer text-xs text-muted-foreground hover:text-foreground">回调地址</summary>
            <p className="mt-2 text-xs text-muted-foreground">
              企微回调 URL：<span className="font-data break-all">{callbackQuery.data.wecom_callback_path}</span>
              。飞书回调 URL：<span className="font-data break-all">{callbackQuery.data.feishu_callback_path}</span>
              。把完整 URL 配到企业微信或飞书应用后台。`platform_token` 必须带上，不能省略。
            </p>
          </details>
        ) : null}
        </div>
        {isAdmin ? (
          <Button type="button" variant="ghost" size="sm" onClick={() => setCreating((current) => !current)}>
            {creating ? "收起" : "新建渠道"}
          </Button>
        ) : null}
      </div>

      {channelsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载通知渠道</p> : null}
      {channelsQuery.isError ? (
        <StatusNotice title="渠道加载失败" nextStep="检查网络后重试，或确认渠道接口可用。" />
      ) : null}
      {!channelsQuery.isLoading && !channelsQuery.isError && items.length === 0 ? (
        <StatusNotice title="还没有通知渠道" nextStep="添加企业微信或飞书渠道后，先点测试通知确认能发出去。" />
      ) : null}

      {testResult ? (
        testResult.ok ? (
          <StatusNotice title="测试通知成功" nextStep="渠道已发出测试消息。可以把它配进升级策略。" />
        ) : (
          <StatusNotice
            title="测试通知失败"
            nextStep={`${testResult.error ?? "渠道没有发出消息"}。请核对密钥和网络后重试。`}
          />
        )
      ) : null}

      {/* 渠道列表：密钥只显示末尾 4 位。可测试、启停、删除。 */}
      {items.length > 0 ? (
        <ul className="divide-y divide-border surface">
          {items.map((item) => (
            <li key={item.id} className="group flex min-h-[52px] flex-wrap items-center justify-between gap-2 px-5 py-3 text-sm">
              <div>
                <p className="font-medium">
                  {item.name}
                  <span className="ml-2 text-xs text-muted-foreground">{item.enabled ? "启用" : "停用"}</span>
                </p>
                <p className="font-data text-xs text-muted-foreground">
                  {channelTypeLabel(item.type)} · 密钥 {maskSuffix(item.secret_suffix)}
                </p>
              </div>
              {isAdmin ? (
                <div className="flex gap-1 opacity-100 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100">
                  <Button type="button" variant="ghost" size="sm" onClick={() => void testChannel(item)}>
                    测试通知
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() =>
                      void mutations.updateChannel.mutateAsync({ id: item.id, body: { enabled: !item.enabled } })
                    }
                  >
                    {item.enabled ? "停用" : "启用"}
                  </Button>
                  <Button type="button" variant="ghost" size="sm" onClick={() => void mutations.deleteChannel.mutateAsync(item.id)}>
                    删除
                  </Button>
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}

      {/* 新建渠道表单默认收起。日常是测通知和看启用状态，不是每次都新建。 */}
      {isAdmin && creating ? (
      <form className="space-y-4 surface px-4 py-3" onSubmit={(event) => void submit(event)}>
        <div className="grid gap-3 md:grid-cols-2">
          <div className="space-y-1">
            <Label htmlFor="channel-name">名称</Label>
            <Input
              id="channel-name"
              value={form.name}
              onChange={(event) => setForm({ ...form, name: event.target.value })}
              required
            />
          </div>
          <label className="space-y-1 text-sm">
            类型
            <select
              className={selectClass}
              value={form.type}
              onChange={(event) => setForm({ ...form, type: event.target.value })}
            >
              <option value="wecom_bot">企业微信群机器人</option>
              <option value="wecom_app">企业微信应用</option>
              <option value="feishu_bot">飞书群机器人</option>
              <option value="feishu_app">飞书应用</option>
            </select>
          </label>
        </div>
        {/* 按渠道类型只展示需要的字段，避免把企微应用密钥填进群机器人表单。 */}
        {form.type === "wecom_bot" || form.type === "feishu_bot" ? (
          <div className="space-y-1">
            <Label htmlFor="webhook-url">Webhook URL</Label>
            <Input
              id="webhook-url"
              value={form.webhook_url}
              onChange={(event) => setForm({ ...form, webhook_url: event.target.value })}
              required
            />
          </div>
        ) : null}
        {form.type === "feishu_bot" ? (
          <div className="space-y-1">
            <Label htmlFor="bot-secret">签名密钥（可选）</Label>
            <Input
              id="bot-secret"
              value={form.secret}
              onChange={(event) => setForm({ ...form, secret: event.target.value })}
            />
          </div>
        ) : null}
        {form.type === "wecom_app" ? (
          <div className="grid gap-3 md:grid-cols-2">
            <Field label="Corp ID" value={form.corp_id} onChange={(corp_id) => setForm({ ...form, corp_id })} />
            <Field label="Agent ID" value={form.agent_id} onChange={(agent_id) => setForm({ ...form, agent_id })} />
            <Field label="Secret" value={form.secret} onChange={(secret) => setForm({ ...form, secret })} />
            <Field label="Token" value={form.token} onChange={(token) => setForm({ ...form, token })} />
            <Field
              label="EncodingAESKey"
              value={form.encoding_aes_key}
              onChange={(encoding_aes_key) => setForm({ ...form, encoding_aes_key })}
            />
          </div>
        ) : null}
        {form.type === "feishu_app" ? (
          <div className="grid gap-3 md:grid-cols-2">
            <Field label="App ID" value={form.app_id} onChange={(app_id) => setForm({ ...form, app_id })} />
            <Field label="App Secret" value={form.app_secret} onChange={(app_secret) => setForm({ ...form, app_secret })} />
            <Field
              label="Verification Token"
              value={form.verification_token}
              onChange={(verification_token) => setForm({ ...form, verification_token })}
            />
            <Field label="Encrypt Key" value={form.encrypt_key} onChange={(encrypt_key) => setForm({ ...form, encrypt_key })} />
          </div>
        ) : null}
        <Button type="submit">添加渠道</Button>
      </form>
      ) : null}
      {mutations.createChannel.isError || mutations.updateChannel.isError || mutations.deleteChannel.isError ? (
        <StatusNotice title="渠道保存失败" nextStep="检查必填密钥后重试。已被策略引用的渠道不能删除。" />
      ) : null}
    </section>
  );
}

/** 渠道表单里的通用字段。Encrypt Key 和可选签名密钥允许为空。 */
function Field({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  const id = label.replace(/\s+/g, "-").toLowerCase();
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        required={label !== "Encrypt Key" && label !== "签名密钥（可选）"}
      />
    </div>
  );
}
