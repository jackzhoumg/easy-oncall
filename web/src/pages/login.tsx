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

// 登录页左侧先讲值班痛点，再讲平台怎么接住。文案对应调研里的漏看、噪音和无人认领。
const pains = [
  "告警散落在多个群里，值班人很难判断自己有没有漏看。",
  "重复告警刷屏，真正要处理的故障被淹没。",
  "没人认领时，故障会停在原地，也不会自动找下一个人。",
];

const capabilities = [
  "一个值班台收口待认领、即将升级和我的待办。",
  "去重、聚合、静默和抑制，先把噪音压下去。",
  "未认领会按排班升级，避免故障停在没人处理的状态。",
  "企业微信和飞书里可以直接认领、延时或关闭。",
  "内外网拨测失败后，会自动进入同一套值班闭环。",
  "统计、知识库和周报，方便交接和复盘。",
];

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
 * 本地账号登录页。登录成功后服务端写入会话 Cookie，这里再把用户资料交给上层做 session restore 缓存。
 * 启用 OIDC 后，同一页还可以跳到公司身份源；回调成功后仍由本系统发自己的会话。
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
    <div className="grid min-h-svh bg-background lg:grid-cols-[minmax(22rem,34rem)_1fr]">
      <aside className="relative order-2 flex flex-col justify-between overflow-hidden bg-rail px-7 py-8 text-rail-foreground lg:order-1 lg:px-10 lg:py-10">
        <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(circle_at_18%_8%,rgba(61,190,165,0.2),transparent_46%)]" />
        <div className="relative">
          <span className="grid size-10 place-items-center rounded-xl bg-sidebar-primary text-sm font-semibold text-sidebar-primary-foreground">
            EO
          </span>
          <p className="mt-6 text-3xl font-semibold tracking-tight">Easy Oncall</p>
          <p className="mt-3 max-w-md text-base leading-7 text-rail-foreground/78">
            把散落的告警收成一条值班闭环：有人认领，没人认领就升级，处理过程留在同一处。
          </p>

          <section className="mt-8">
            <h2 className="text-sm font-medium text-rail-foreground/55">现在常见的问题</h2>
            <ul className="mt-3 space-y-2.5">
              {pains.map((item) => (
                <li key={item} className="border-l-2 border-p2/70 pl-3 text-sm leading-6 text-rail-foreground/82">
                  {item}
                </li>
              ))}
            </ul>
          </section>

          <section className="mt-8">
            <h2 className="text-sm font-medium text-rail-foreground/55">平台会接住这些事</h2>
            <ul className="mt-3 grid gap-2.5 sm:grid-cols-2">
              {capabilities.map((item) => (
                <li key={item} className="rounded-lg border border-white/8 bg-white/4 px-3 py-2.5 text-sm leading-6 text-rail-foreground/86">
                  {item}
                </li>
              ))}
            </ul>
          </section>
        </div>
        <p className="relative mt-8 font-data text-xs text-rail-foreground/55">会话 12 小时，时区 Asia/Shanghai</p>
      </aside>
      <main className="order-1 flex items-center justify-center px-6 py-10 lg:order-2">
        <form className="surface w-full max-w-md space-y-5 p-7" onSubmit={onSubmit}>
          <div>
            <h1 className="text-2xl font-semibold tracking-tight">登录 Easy Oncall</h1>
            <p className="mt-2 text-sm leading-6 text-muted-foreground">
              {oidcEnabled
                ? "可以用公司账号登录，也可以继续使用管理员创建的本地账号。"
                : "使用管理员创建的本地账号。没有账号时请联系管理员开通。"}
            </p>
          </div>
          {oidcEnabled ? (
            <Button type="button" variant="outline" className="h-10 w-full" onClick={() => (window.location.href = "/api/v1/oidc/start")}>
              使用公司账号登录
            </Button>
          ) : null}
          {forceSSO ? (
            <p className="text-sm text-muted-foreground">普通成员必须走公司账号。管理员仍可用下面的本地密码登录。</p>
          ) : null}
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
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <Button type="submit" className="h-10 w-full" disabled={pending}>
            {pending ? "正在登录" : "登录"}
          </Button>
        </form>
      </main>
    </div>
  );
}
