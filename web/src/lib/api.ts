/** 把 HTTP 状态映射成前端可分支处理的错误种类，页面据此展示“重新登录 / 无权限 / 加载失败”。 */
export type ApiErrorKind = "unauthorized" | "forbidden" | "load_failed";

/** 统一的 API 错误。status 为 0 表示 fetch 本身失败（断网、CORS、服务没起来）。 */
export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  readonly status: number;

  constructor(kind: ApiErrorKind, status: number) {
    super(kind);
    this.kind = kind;
    this.status = status;
    this.name = "ApiError";
  }
}

/** 从 fetch 的多种入参形态里取出 URL 字符串，方便测试或日志打印。 */
export function requestUrl(input: RequestInfo | URL) {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

/**
 * 带会话 Cookie 的 JSON 请求封装。
 * credentials: "include" 让浏览器自动带上登录 Cookie，前端不必自己存 token。
 * 401/403 单独分类，其余非 2xx 都当成加载失败；204 没有 body，返回 undefined。
 */
export async function apiJson<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, {
      credentials: "include",
      ...init,
      headers: {
        // 只有带 body 时才声明 JSON，避免 GET 请求多出一个无意义的 Content-Type。
        ...(init?.body ? { "Content-Type": "application/json" } : {}),
        ...init?.headers,
      },
    });
  } catch {
    throw new ApiError("load_failed", 0);
  }
  if (response.status === 401) throw new ApiError("unauthorized", 401);
  if (response.status === 403) throw new ApiError("forbidden", 403);
  if (!response.ok) throw new ApiError("load_failed", response.status);
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

/** 后端列表接口的通用分页结构。 */
export type ListResponse<T> = {
  items: T[];
  page: number;
  page_size: number;
  total: number;
};
