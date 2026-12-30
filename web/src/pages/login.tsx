import { useEffect, useState, type FormEvent } from "react";
import { Eye, EyeOff } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { LocaleSwitch, useLocale } from "@/lib/i18n";
import { loginRequest, RequestError, storeUser, type SessionUser } from "@/lib/session";

type LoginPageProps = {
  onLoggedIn: (user: SessionUser) => void;
};

const oidcErrorCopy: Record<string, { zh: string; en: string }> = {
  not_provisioned: {
    zh: "这个公司账号还没有对应的本地成员。请管理员先开通账号，或打开“登录即创建账号”。",
    en: "This company account is not linked to a local member yet.",
  },
  oidc_disabled: {
    zh: "单点登录还没启用。请管理员先在设置里配好身份源。",
    en: "SSO is not enabled. Ask an administrator to configure the identity provider.",
  },
  sso_required: {
    zh: "当前成员只能用公司账号登录。",
    en: "This member can only sign in with the company account.",
  },
  invalid_state: {
    zh: "登录已过期，请重新点公司账号登录。",
    en: "The sign-in expired. Start company account login again.",
  },
  token_exchange_failed: {
    zh: "身份源没有返回可用的登录结果。请检查 Client Secret 和回调地址。",
    en: "The identity provider did not return a usable login result.",
  },
  invalid_token: {
    zh: "身份源返回的登录凭证校验失败。",
    en: "The identity provider token failed validation.",
  },
  missing_subject: {
    zh: "身份源没有返回稳定用户 ID。",
    en: "The identity provider did not return a stable user ID.",
  },
  ambiguous_user: {
    zh: "邮箱、用户名或手机号匹配到了不同成员，请管理员先整理账号。",
    en: "Email, username, or phone matched different members.",
  },
  idp_denied: {
    zh: "身份源拒绝了这次登录。",
    en: "The identity provider denied this sign-in.",
  },
  sync_failed: {
    zh: "登录成功，但角色或团队同步失败。",
    en: "Sign-in succeeded, but role or team sync failed.",
  },
};

/**
 * 登录首页：左侧讲清楚平台能做什么，右侧完成登录。中英文可切换。
 */
export function LoginPage({ onLoggedIn }: LoginPageProps) {
  const { locale, t } = useLocale();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [oidcEnabled, setOidcEnabled] = useState(false);
  const [forceSSO, setForceSSO] = useState(false);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const oidcError = params.get("oidc_error");
    if (oidcError) {
      setError(oidcErrorCopy[oidcError]?.[locale] ?? t("loginOidcFailed"));
    }
    void fetch("/api/v1/auth/methods", { credentials: "include" })
      .then(async (response) => {
        if (!response.ok) return;
        const body = (await response.json()) as { oidc_enabled?: boolean; force_sso?: boolean };
        setOidcEnabled(Boolean(body.oidc_enabled));
        setForceSSO(Boolean(body.force_sso));
      })
      .catch(() => {
        setOidcEnabled(false);
      });
  }, [locale, t]);

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      const user = await loginRequest(username, password);
      storeUser(user);
      onLoggedIn(user);
    } catch (error) {
      if (error instanceof RequestError && error.kind === "invalid_credentials") {
        setError(t("loginInvalid"));
      } else if (error instanceof RequestError && error.kind === "sso_required") {
        setError(t("loginSsoRequired"));
      } else {
        setError(t("loginLoadFailure"));
      }
    } finally {
      setPending(false);
    }
  }

  const features = [
    { title: t("loginFeatureNoise"), body: t("loginFeatureNoiseBody") },
    { title: t("loginFeatureOncall"), body: t("loginFeatureOncallBody") },
    { title: t("loginFeatureProbe"), body: t("loginFeatureProbeBody") },
    { title: t("loginFeatureKeys"), body: t("loginFeatureKeysBody") },
  ];

  return (
    <div className="min-h-svh bg-background text-foreground lg:grid lg:grid-cols-[minmax(0,1.2fr)_minmax(24rem,0.8fr)]">
      <section className="flex flex-col border-b border-border px-6 py-8 sm:px-10 lg:border-r lg:border-b-0 lg:px-12 lg:py-10">
        <p className="text-sm font-medium tracking-tight">{t("brand")}</p>
        <div className="mt-10 max-w-xl lg:mt-16">
          <h1 className="text-4xl font-medium tracking-tight xl:text-[2.75rem] xl:leading-[1.15]">{t("loginHero")}</h1>
          <p className="mt-4 max-w-lg text-[15px] leading-7 text-zinc-400">{t("loginHeroSub")}</p>
        </div>
        <dl className="mt-10 max-w-xl divide-y divide-border border-y border-border">
          {features.map((feature) => (
            <div key={feature.title} className="grid gap-1 py-3.5 sm:grid-cols-[8.5rem_minmax(0,1fr)] sm:gap-6">
              <dt className="text-[13px] font-medium">{feature.title}</dt>
              <dd className="text-[13px] leading-6 text-zinc-400">{feature.body}</dd>
            </div>
          ))}
        </dl>
        <div className="mt-10 overflow-hidden rounded-md border border-border bg-card lg:mt-auto">
          <p className="border-b border-border px-4 py-2 text-xs text-muted-foreground">{t("loginPreviewTitle")}</p>
          <div className="flex items-center gap-3 border-b border-border px-4 py-2.5">
            <span className="h-7 w-[3px] rounded-full bg-rose-400 animate-pulse" />
            <span className="rounded-full border border-rose-500/20 bg-rose-500/10 px-1.5 py-0.5 font-data text-[11px] text-rose-400">P1</span>
            <span className="font-data text-xs text-muted-foreground">checkout</span>
            <span className="truncate text-[13px]">{t("loginPreviewP1")}</span>
            <span className="ml-auto font-data text-xs tabular-nums text-muted-foreground">12m 04s</span>
          </div>
          <div className="flex items-center gap-3 px-4 py-2.5">
            <span className="h-7 w-[3px] rounded-full bg-amber-400" />
            <span className="rounded-full border border-amber-500/20 bg-amber-500/10 px-1.5 py-0.5 font-data text-[11px] text-amber-400">P2</span>
            <span className="font-data text-xs text-muted-foreground">payments</span>
            <span className="truncate text-[13px]">{t("loginPreviewP2")}</span>
            <span className="ml-auto font-data text-xs tabular-nums text-muted-foreground">04m 18s</span>
          </div>
        </div>
      </section>

      <section className="flex min-h-[28rem] flex-col px-6 py-8 sm:px-10 lg:min-h-svh">
        <div className="flex justify-end">
          <LocaleSwitch />
        </div>

        <div className="mx-auto flex w-full max-w-[22.5rem] flex-1 flex-col justify-center py-10">
          <h2 className="text-2xl font-medium tracking-tight">{t("loginTitle")}</h2>
          <p className="mt-2 text-sm leading-6 text-zinc-400">{oidcEnabled ? t("loginLeadOidc") : t("loginLeadLocal")}</p>

          {oidcEnabled ? (
            <Button type="button" className="mt-8 h-10 w-full" onClick={() => (window.location.href = "/api/v1/oidc/start")}>
              {t("oidcLogin")}
            </Button>
          ) : null}

          {forceSSO ? <p className="mt-3 text-sm leading-6 text-muted-foreground">{t("forceSsoHint")}</p> : null}

          {oidcEnabled ? (
            <div className="my-6 flex items-center gap-3 text-xs text-muted-foreground">
              <span className="h-px flex-1 bg-border" />
              {t("oidcOrLocal")}
              <span className="h-px flex-1 bg-border" />
            </div>
          ) : null}

          <form className={oidcEnabled ? "space-y-4" : "mt-8 space-y-4"} onSubmit={onSubmit}>
            <div className="space-y-2">
              <Label htmlFor="username">{t("username")}</Label>
              <Input
                id="username"
                name="username"
                autoComplete="username"
                className="h-10"
                value={username}
                onChange={(event) => setUsername(event.target.value)}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="password">{t("password")}</Label>
              <div className="relative">
                <Input
                  id="password"
                  name="password"
                  type={showPassword ? "text" : "password"}
                  autoComplete="current-password"
                  className="h-10 pr-10"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                />
                <button
                  type="button"
                  className="absolute top-1/2 right-2 -translate-y-1/2 rounded-md p-1 text-muted-foreground hover:text-foreground"
                  onClick={() => setShowPassword((current) => !current)}
                  aria-label={showPassword ? t("hidePassword") : t("showPassword")}
                >
                  {showPassword ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
                </button>
              </div>
            </div>
            {error ? (
              <p className="text-sm leading-6 text-destructive" role="alert">
                {error}
              </p>
            ) : null}
            <Button type="submit" variant={oidcEnabled ? "outline" : "default"} className="h-10 w-full" disabled={pending}>
              {pending ? t("loggingIn") : t("login")}
            </Button>
          </form>
        </div>
      </section>
    </div>
  );
}
