import { useEffect, useState, type FormEvent } from "react";
import { Eye, EyeOff } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { errorCopy } from "@/components/status-notice";
import { loginRequest, RequestError, storeUser, type SessionUser } from "@/lib/session";

type LoginPageProps = {
  onLoggedIn: (user: SessionUser) => void;
};

const oidcErrorCopy: Record<string, string> = {
  not_provisioned: "这个公司账号还没有对应的本地成员。请管理员先开通账号，或打开“登录即创建账号”。",
  oidc_disabled: "单点登录还没启用。请管理员先在设置里配好身份源。",
  sso_required: "当前成员只能用公司账号登录。",
  invalid_state: "登录已过期，请重新点公司账号登录。",
  token_exchange_failed: "身份源没有返回可用的登录结果。请检查 Client Secret 和回调地址。",
  invalid_token: "身份源返回的登录凭证校验失败。",
  missing_subject: "身份源没有返回稳定用户 ID。",
  ambiguous_user: "邮箱、用户名或手机号匹配到了不同成员，请管理员先整理账号。",
  idp_denied: "身份源拒绝了这次登录。",
  sync_failed: "登录成功，但角色或团队同步失败。",
};

/**
 * 登录页只保留品牌和登录动作。OIDC 开启后公司账号是主路径，本地密码留给管理员和未接身份源的环境。
 */
export function LoginPage({ onLoggedIn }: LoginPageProps) {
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
      setError(oidcErrorCopy[oidcError] ?? "公司账号登录失败。请重试，或改用本地账号。");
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
  }, []);

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    // 拦住浏览器默认提交，否则页面会整页刷新，React 状态会丢。
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      const user = await loginRequest(username, password);
      storeUser(user);
      onLoggedIn(user);
    } catch (error) {
      if (error instanceof RequestError && error.kind === "invalid_credentials") {
        setError("用户名或密码不对。请核对后再登录，或请管理员重置密码。");
      } else if (error instanceof RequestError && error.kind === "sso_required") {
        setError("当前成员只能用公司账号登录。管理员仍可用本地密码进入。");
      } else {
        setError(errorCopy.login);
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="flex min-h-svh items-center justify-center bg-background px-6 py-12">
      <div className="w-full max-w-[22.5rem]">
        <div className="mb-8">
          <p className="text-sm font-medium tracking-tight text-foreground">Easy Oncall</p>
          <h1 className="mt-3 text-[1.75rem] font-semibold tracking-tight">登录 Easy Oncall</h1>
          <p className="mt-2 text-sm leading-6 text-muted-foreground">
            {oidcEnabled ? "先用公司账号进入值班台。" : "使用管理员创建的本地账号。"}
          </p>
        </div>

        {oidcEnabled ? (
          <Button type="button" className="h-10 w-full" onClick={() => (window.location.href = "/api/v1/oidc/start")}>
            使用公司账号登录
          </Button>
        ) : null}

        {forceSSO ? (
          <p className="mt-3 text-sm leading-6 text-muted-foreground">普通成员必须走公司账号。管理员仍可用下面的本地密码登录。</p>
        ) : null}

        {oidcEnabled ? (
          <div className="my-6 flex items-center gap-3 text-xs text-muted-foreground">
            <span className="h-px flex-1 bg-border" />
            或使用本地账号
            <span className="h-px flex-1 bg-border" />
          </div>
        ) : null}

        <form className={oidcEnabled ? "space-y-4" : "mt-6 space-y-4"} onSubmit={onSubmit}>
          <div className="space-y-2">
            <Label htmlFor="username">用户名</Label>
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
            <Label htmlFor="password">密码</Label>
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
                aria-label={showPassword ? "隐藏密码" : "显示密码"}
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
            {pending ? "正在登录" : "登录"}
          </Button>
        </form>
      </div>
    </div>
  );
}
