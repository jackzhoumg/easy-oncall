export type SessionUser = {
  id: string;
  username: string;
  role: string;
  display_name: string;
};

const USER_KEY = "easy-oncall-user";

export function readStoredUser(): SessionUser | null {
  const raw = sessionStorage.getItem(USER_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as SessionUser;
  } catch {
    return null;
  }
}

export function storeUser(user: SessionUser) {
  sessionStorage.setItem(USER_KEY, JSON.stringify(user));
}

export function clearStoredUser() {
  sessionStorage.removeItem(USER_KEY);
}

export class RequestError extends Error {
  readonly kind: "invalid_credentials" | "load_failed";

  constructor(kind: "invalid_credentials" | "load_failed") {
    super(kind);
    this.kind = kind;
    this.name = "RequestError";
  }
}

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
  if (!response.ok) {
    throw new RequestError("load_failed");
  }
  return (await response.json()) as SessionUser;
}
