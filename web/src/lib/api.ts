export type ApiErrorKind = "unauthorized" | "forbidden" | "load_failed";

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

export function requestUrl(input: RequestInfo | URL) {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

export async function apiJson<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, {
      credentials: "include",
      ...init,
      headers: {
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

export type ListResponse<T> = {
  items: T[];
  page: number;
  page_size: number;
  total: number;
};
