/** 当前登录用户。真正的会话凭证在 HttpOnly Cookie 里，这里只缓存展示用的资料。 */
export type SessionUser = {
  id: string;
  username: string;
  role: string;
  display_name: string;
};

const USER_KEY = "easy-oncall-user";

/**
 * 从 sessionStorage 读出上次登录用户。
 * sessionStorage 随标签页关闭而清空，比 localStorage 更适合“本次打开浏览器”的展示缓存。
 * 注意：这不是鉴权依据，刷新后仍要以 /api/v1/me 的结果为准。
 */
export function readStoredUser(): SessionUser | null {
  const raw = sessionStorage.getItem(USER_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as SessionUser;
  } catch {
    return null;
  }
}

/** 登录成功或会话探测成功后，把用户资料写入 sessionStorage，方便壳层立刻显示姓名。 */
export function storeUser(user: SessionUser) {
  sessionStorage.setItem(USER_KEY, JSON.stringify(user));
}

/** 会话失效或探测到未登录时清掉本地用户缓存。 */
export function clearStoredUser() {
  sessionStorage.removeItem(USER_KEY);
}

/** 登录/探测专用错误。invalid_credentials 对应 401，load_failed 对应网络或其它失败。 */
export class RequestError extends Error {
  readonly kind: "invalid_credentials" | "sso_required" | "load_failed";

  constructor(kind: "invalid_credentials" | "sso_required" | "load_failed") {
    super(kind);
    this.kind = kind;
    this.name = "RequestError";
  }
}

/**
 * 会话恢复探测：带 Cookie 请求 /api/v1/me。
 * 401 返回 null（未登录）；其它失败抛错，让启动页显示重试而不是误进登录页。
 */
export async function probeSession(): Promise<SessionUser | null> {
  let response: Response;
  try {
    response = await fetch("/api/v1/me", { credentials: "include" });
  } catch {
    throw new RequestError("load_failed");
  }
  if (response.status === 401) return null;
  if (!response.ok) {
    throw new RequestError("load_failed");
  }
  return (await response.json()) as SessionUser;
}

/**
 * 本地账号登录。成功后服务端 Set-Cookie，后续请求靠 credentials: "include" 自动带上。
 * 401 表示用户名或密码错误，不要和“服务挂了”混在一起提示。
 */
export async function loginRequest(username: string, password: string): Promise<SessionUser> {
  let response: Response;
  try {
    response = await fetch("/api/v1/login", {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
    });
  } catch {
    throw new RequestError("load_failed");
  }
  if (response.status === 401) {
    throw new RequestError("invalid_credentials");
  }
  if (response.status === 403) {
    throw new RequestError("sso_required");
  }
  if (!response.ok) {
    throw new RequestError("load_failed");
  }
  return (await response.json()) as SessionUser;
}

/**
 * 退出登录。服务端删除会话并清掉 HttpOnly Cookie，前端随后清掉展示用的用户缓存。
 * Cookie 前端读不到，所以必须走这个接口，不能只清 sessionStorage。
 */
export async function logoutRequest(): Promise<void> {
  let response: Response;
  try {
    response = await fetch("/api/v1/logout", {
      method: "POST",
      credentials: "include",
    });
  } catch {
    throw new RequestError("load_failed");
  }
  if (!response.ok) {
    throw new RequestError("load_failed");
  }
}
