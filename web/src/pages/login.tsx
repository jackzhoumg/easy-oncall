import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { errorCopy } from "@/components/status-notice";
import { loginRequest, RequestError, storeUser, type SessionUser } from "@/lib/session";

type LoginPageProps = {
  onLoggedIn: (user: SessionUser) => void;
};

/**
 * 本地账号登录页。登录成功后服务端写入会话 Cookie，这里再把用户资料交给上层做 session restore 缓存。
 */
export function LoginPage({ onLoggedIn }: LoginPageProps) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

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
      } else {
        setError(errorCopy.login);
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="grid min-h-svh bg-background md:grid-cols-[minmax(16rem,22rem)_1fr]">
      <aside className="flex flex-col justify-between bg-rail px-6 py-8 text-rail-foreground">
        <div>
          <p className="text-lg font-semibold">Easy Oncall</p>
          <p className="mt-2 text-sm text-rail-foreground/75">本地账号登录后进入值班台，处理待认领故障。</p>
        </div>
        <p className="font-data text-xs text-rail-foreground/70">会话 12 小时 · Asia/Shanghai</p>
      </aside>
      <main className="flex items-center px-6 py-10">
        <form className="w-full max-w-sm space-y-4" onSubmit={onSubmit}>
          <h1 className="text-2xl font-semibold">登录 Easy Oncall</h1>
          <p className="text-sm text-muted-foreground">使用管理员创建的本地账号。没有账号时请联系管理员开通。</p>
          <div className="space-y-2">
            <Label htmlFor="username">用户名</Label>
            <Input
              id="username"
              name="username"
              autoComplete="username"
              value={username}
              onChange={(event) => setUsername(event.target.value)}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="password">密码</Label>
            <Input
              id="password"
              name="password"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
            />
          </div>
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <Button type="submit" disabled={pending}>
            登录
          </Button>
        </form>
      </main>
    </div>
  );
}
