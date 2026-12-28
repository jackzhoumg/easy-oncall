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

export async function probeSession(): Promise<SessionUser | null> {
  try {
    const response = await fetch("/api/v1/me", { credentials: "include" });
    if (!response.ok) return null;
    return (await response.json()) as SessionUser;
  } catch {
    return null;
  }
}

export async function loginRequest(username: string, password: string): Promise<SessionUser> {
  const response = await fetch("/api/v1/login", {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username, password }),
  });
  if (!response.ok) {
    throw new Error("invalid_credentials");
  }
  return (await response.json()) as SessionUser;
}
