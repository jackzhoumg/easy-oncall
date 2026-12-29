import { useEffect, useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useTeamsQuery } from "@/features/schedules/queries";
import { useOIDCSettingsQuery, useSettingsMutations, type OIDCSettings } from "@/features/settings/queries";

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

/** 把接口返回的配置填进表单。密钥永远留空，保存时留空表示不改。 */
function formFromSettings(settings: OIDCSettings) {
  return {
    enabled: settings.enabled,
    issuer: settings.issuer,
    client_id: settings.client_id,
    client_secret: "",
    email_claim: settings.email_claim,
    username_claim: settings.username_claim,
    phone_claim: settings.phone_claim,
    subject_claim: settings.subject_claim,
    auto_create: settings.auto_create,
    force_sso: settings.force_sso,
    sync_roles: settings.sync_roles,
    role_claim: settings.role_claim,
    default_roles: settings.default_roles.join(","),
    sync_teams: settings.sync_teams,
    team_claim: settings.team_claim,
    default_team_ids: settings.default_team_ids,
  };
}

/**
 * 单点登录配置。对接方式对齐 FlashDuty：先配身份源，再决定匹配字段、是否自动建号、是否同步角色和团队。
 */
export function OIDCPanel() {
  const settingsQuery = useOIDCSettingsQuery();
  const teamsQuery = useTeamsQuery();
  const mutations = useSettingsMutations();
  const [form, setForm] = useState(() =>
    formFromSettings({
      enabled: false,
      issuer: "",
      client_id: "",
      client_secret_set: false,
      email_claim: "email",
      username_claim: "preferred_username",
      phone_claim: "phone_number",
      subject_claim: "sub",
      scopes: ["openid", "profile", "email", "phone"],
      auto_create: false,
      force_sso: false,
      sync_roles: false,
      role_claim: "roles",
      default_roles: [],
      sync_teams: false,
      team_claim: "teams",
      default_team_ids: [],
      redirect_url: "",
    }),
  );

  useEffect(() => {
    if (settingsQuery.data) {
      setForm(formFromSettings(settingsQuery.data));
    }
  }, [settingsQuery.data]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    await mutations.saveOIDC.mutateAsync({
      enabled: form.enabled,
      issuer: form.issuer.trim(),
      client_id: form.client_id.trim(),
      client_secret: form.client_secret,
      email_claim: form.email_claim.trim(),
      username_claim: form.username_claim.trim(),
      phone_claim: form.phone_claim.trim(),
      subject_claim: form.subject_claim.trim(),
      auto_create: form.auto_create,
      force_sso: form.force_sso,
      sync_roles: form.sync_roles,
      role_claim: form.role_claim.trim(),
      default_roles: form.default_roles
        .split(",")
        .map((item) => item.trim())
        .filter(Boolean),
      sync_teams: form.sync_teams,
      team_claim: form.team_claim.trim(),
      default_team_ids: form.default_team_ids,
    });
    setForm((current) => ({ ...current, client_secret: "" }));
  }

  const teams = teamsQuery.data?.items ?? [];

  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">单点登录</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          用公司身份源登录。先按稳定用户 ID 绑定，对不上再按邮箱、用户名或手机号匹配。默认不会自动创建账号。
        </p>
      </div>
      {settingsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载单点登录配置</p> : null}
      {settingsQuery.isError ? <StatusNotice title="单点登录配置加载失败" nextStep="确认当前账号是管理员后重试。" /> : null}
      {settingsQuery.data ? (
        <form className="grid gap-3 rounded-md border border-border bg-card p-4 md:grid-cols-2" onSubmit={(event) => void submit(event)}>
          <label className="flex items-center gap-2 text-sm md:col-span-2">
            <input
              type="checkbox"
              checked={form.enabled}
              onChange={(event) => setForm({ ...form, enabled: event.target.checked })}
            />
            启用 OIDC 登录
          </label>
          <div className="space-y-1 md:col-span-2">
            <Label htmlFor="oidc-issuer">Issuer</Label>
            <Input
              id="oidc-issuer"
              className="font-data"
              value={form.issuer}
              onChange={(event) => setForm({ ...form, issuer: event.target.value })}
              placeholder="https://sso.example.com/application/o/easy-oncall/"
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="oidc-client-id">Client ID</Label>
            <Input
              id="oidc-client-id"
              className="font-data"
              value={form.client_id}
              onChange={(event) => setForm({ ...form, client_id: event.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="oidc-client-secret">Client Secret</Label>
            <Input
              id="oidc-client-secret"
              type="password"
              value={form.client_secret}
              onChange={(event) => setForm({ ...form, client_secret: event.target.value })}
              placeholder={settingsQuery.data.client_secret_set ? "已保存，留空则不改" : "首次启用必须填写"}
            />
          </div>
          <div className="space-y-1 md:col-span-2">
            <Label htmlFor="oidc-redirect">回调地址</Label>
            <Input id="oidc-redirect" className="font-data" value={settingsQuery.data.redirect_url} readOnly />
            <p className="text-xs text-muted-foreground">把这个地址填到身份源的 Redirect URI。必须和浏览器访问的域名一致。</p>
          </div>
          <div className="space-y-1">
            <Label htmlFor="oidc-subject-claim">稳定用户 ID 字段</Label>
            <Input
              id="oidc-subject-claim"
              className="font-data"
              value={form.subject_claim}
              onChange={(event) => setForm({ ...form, subject_claim: event.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="oidc-email-claim">邮箱字段</Label>
            <Input
              id="oidc-email-claim"
              className="font-data"
              value={form.email_claim}
              onChange={(event) => setForm({ ...form, email_claim: event.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="oidc-username-claim">用户名字段</Label>
            <Input
              id="oidc-username-claim"
              className="font-data"
              value={form.username_claim}
              onChange={(event) => setForm({ ...form, username_claim: event.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="oidc-phone-claim">手机号字段</Label>
            <Input
              id="oidc-phone-claim"
              className="font-data"
              value={form.phone_claim}
              onChange={(event) => setForm({ ...form, phone_claim: event.target.value })}
            />
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={form.auto_create}
              onChange={(event) => setForm({ ...form, auto_create: event.target.checked })}
            />
            登录即创建账号
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={form.force_sso}
              onChange={(event) => setForm({ ...form, force_sso: event.target.checked })}
            />
            成员仅支持 SSO 登录
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={form.sync_roles}
              onChange={(event) => setForm({ ...form, sync_roles: event.target.checked })}
            />
            登录时同步角色
          </label>
          <div className="space-y-1">
            <Label htmlFor="oidc-role-claim">角色字段</Label>
            <Input
              id="oidc-role-claim"
              className="font-data"
              value={form.role_claim}
              onChange={(event) => setForm({ ...form, role_claim: event.target.value })}
            />
          </div>
          <div className="space-y-1 md:col-span-2">
            <Label htmlFor="oidc-default-roles">新成员默认角色</Label>
            <Input
              id="oidc-default-roles"
              value={form.default_roles}
              onChange={(event) => setForm({ ...form, default_roles: event.target.value })}
              placeholder="通常留空。可填 admin 或 member"
            />
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={form.sync_teams}
              onChange={(event) => setForm({ ...form, sync_teams: event.target.checked })}
            />
            登录时同步团队
          </label>
          <div className="space-y-1">
            <Label htmlFor="oidc-team-claim">团队字段</Label>
            <Input
              id="oidc-team-claim"
              className="font-data"
              value={form.team_claim}
              onChange={(event) => setForm({ ...form, team_claim: event.target.value })}
            />
          </div>
          <div className="space-y-1 md:col-span-2">
            <Label htmlFor="oidc-default-teams">新成员默认团队</Label>
            <select
              id="oidc-default-teams"
              className={selectClass}
              multiple
              value={form.default_team_ids}
              onChange={(event) =>
                setForm({
                  ...form,
                  default_team_ids: Array.from(event.target.selectedOptions).map((option) => option.value),
                })
              }
            >
              {teams.map((team) => (
                <option key={team.id} value={team.id}>
                  {team.name}
                </option>
              ))}
            </select>
            <p className="text-xs text-muted-foreground">默认团队只作用于本次登录新建的成员。选中的团队在清空前不能删除。</p>
          </div>
          <div className="md:col-span-2">
            <Button type="submit" disabled={mutations.saveOIDC.isPending}>
              {mutations.saveOIDC.isPending ? "正在保存" : "保存单点登录"}
            </Button>
          </div>
        </form>
      ) : null}
      {mutations.saveOIDC.isError ? (
        <StatusNotice title="单点登录保存失败" nextStep="启用时必须填写 Issuer、Client ID 和 Secret，并且至少配置邮箱字段，或同时配置用户名和手机号字段。" />
      ) : null}
      {mutations.saveOIDC.isSuccess ? <p className="text-sm text-muted-foreground">单点登录配置已保存。</p> : null}
    </section>
  );
}
