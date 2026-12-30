import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { App } from "./app";

const loginLoadFailure = "登录失败。请确认 API 可用后重试。";
const sessionLoadFailure = "无法确认登录状态。请确认 API 可用后重试。";

const adminUser = {
  id: "user-admin",
  username: "admin",
  role: "admin",
  display_name: "Admin",
};

const memberUser = {
  id: "user-member",
  username: "alice",
  role: "member",
  display_name: "Alice",
};

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function mockFetch(handler: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response> | Response) {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      try {
        return Promise.resolve(handler(input, init));
      } catch (error) {
        return Promise.reject(error);
      }
    }),
  );
}

function requestUrl(input: RequestInfo | URL) {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

function emptyList() {
  return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
}

function mockLoggedIn(user = adminUser) {
  mockFetch((input) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) {
      return jsonResponse(200, user);
    }
    if (url.includes("/overrides")) {
      return jsonResponse(200, []);
    }
    if (url.includes("/oncall")) {
      return jsonResponse(400, { error: "invalid_schedule" });
    }
    if (url.includes("/api/v1/stats/overview")) {
      return jsonResponse(200, {
        alert_count: 0,
        incident_count: 0,
        noise_reduction: 0,
        mtta_seconds: 0,
        mttr_seconds: 0,
        ack_rate: 0,
        escalate_rate: 0,
        auto_resolve_rate: 0,
        top_fingerprints: [],
        user_stats: [],
      });
    }
    if (
      url.includes("/api/v1/incidents") ||
      url.includes("/api/v1/schedules") ||
      url.includes("/api/v1/users") ||
      url.includes("/api/v1/services") ||
      url.includes("/api/v1/integrations") ||
      url.includes("/api/v1/channels") ||
      url.includes("/api/v1/silences") ||
      url.includes("/api/v1/escalation-policies") ||
      url.includes("/api/v1/teams")
    ) {
      return emptyList();
    }
    return jsonResponse(401, { error: "unauthorized" });
  });
}

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  document.documentElement.classList.remove("dark", "light");
  mockFetch(() => jsonResponse(401, { error: "unauthorized" }));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("redirects anonymous user to login", async () => {
  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );
  expect(await screen.findByRole("heading", { name: "登录 EasyOncall" })).toBeInTheDocument();
});

test("does not flash login while session probe is in flight", async () => {
  let resolveMe: (value: Response) => void = () => {};
  const mePromise = new Promise<Response>((resolve) => {
    resolveMe = resolve;
  });
  mockFetch((input) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) {
      return mePromise;
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  expect(screen.queryByRole("heading", { name: "登录 EasyOncall" })).not.toBeInTheDocument();
  expect(screen.getByText("正在确认登录状态")).toBeInTheDocument();

  resolveMe(jsonResponse(200, adminUser));
  expect(await screen.findByRole("heading", { name: "值班台" })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "登录 EasyOncall" })).not.toBeInTheDocument();
});

test("logs in and opens the desk", async () => {
  const user = userEvent.setup();
  let loggedIn = false;
  mockFetch((input, init) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/login") && init?.method === "POST") {
      loggedIn = true;
      return jsonResponse(200, adminUser);
    }
    if (url.includes("/api/v1/me")) {
      return loggedIn ? jsonResponse(200, adminUser) : jsonResponse(401, { error: "unauthorized" });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "登录 EasyOncall" });
  await user.type(screen.getByLabelText("用户名"), "admin");
  await user.type(screen.getByLabelText("密码"), "admin-pass");
  await user.click(screen.getByRole("button", { name: "登录" }));

  expect(await screen.findByRole("heading", { name: "值班台" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "值班台" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "故障" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "排班" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "分析" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "设置" })).toBeInTheDocument();
});

test("shows invalid credentials next step", async () => {
  const user = userEvent.setup();
  mockFetch((input, init) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/login") && init?.method === "POST") {
      return jsonResponse(401, { error: "invalid_credentials" });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/login"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "登录 EasyOncall" });
  await user.type(screen.getByLabelText("用户名"), "admin");
  await user.type(screen.getByLabelText("密码"), "wrong");
  await user.click(screen.getByRole("button", { name: "登录" }));

  expect(await screen.findByText("用户名或密码不正确。请核对后重试，或联系管理员重置密码。")).toBeInTheDocument();
  expect(screen.queryByText(loginLoadFailure)).not.toBeInTheDocument();
});

test("login network failure shows a load-failure next step", async () => {
  const user = userEvent.setup();
  mockFetch((input, init) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/login") && init?.method === "POST") {
      throw new TypeError("Failed to fetch");
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/login"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "登录 EasyOncall" });
  await user.type(screen.getByLabelText("用户名"), "admin");
  await user.type(screen.getByLabelText("密码"), "admin-pass");
  await user.click(screen.getByRole("button", { name: "登录" }));

  expect(await screen.findByText(loginLoadFailure)).toBeInTheDocument();
  expect(screen.queryByText("用户名或密码不正确。请核对后重试，或联系管理员重置密码。")).not.toBeInTheDocument();
});

test("login 5xx shows a load-failure next step", async () => {
  const user = userEvent.setup();
  mockFetch((input, init) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/login") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/login"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "登录 EasyOncall" });
  await user.type(screen.getByLabelText("用户名"), "admin");
  await user.type(screen.getByLabelText("密码"), "admin-pass");
  await user.click(screen.getByRole("button", { name: "登录" }));

  expect(await screen.findByText(loginLoadFailure)).toBeInTheDocument();
  expect(screen.queryByText("用户名或密码不正确。请核对后重试，或联系管理员重置密码。")).not.toBeInTheDocument();
});

test("session probe network failure shows retry instead of login", async () => {
  mockFetch(() => {
    throw new TypeError("Failed to fetch");
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText(sessionLoadFailure)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "登录 EasyOncall" })).not.toBeInTheDocument();
});

test("session probe 5xx shows retry instead of login", async () => {
  mockFetch((input) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) {
      return jsonResponse(500, { error: "internal_error" });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText(sessionLoadFailure)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "登录 EasyOncall" })).not.toBeInTheDocument();
});

test("session probe retry restores an authenticated session", async () => {
  const user = userEvent.setup();
  let meCalls = 0;
  mockFetch((input) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) {
      meCalls += 1;
      if (meCalls === 1) {
        return jsonResponse(500, { error: "internal_error" });
      }
      return jsonResponse(200, adminUser);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText(sessionLoadFailure)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "重试" }));
  expect(await screen.findByRole("heading", { name: "值班台" })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "登录 EasyOncall" })).not.toBeInTheDocument();
});

test("opens command palette with Meta+K", async () => {
  mockLoggedIn();

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "值班台" });
  await userEvent.keyboard("{Meta>}k{/Meta}");
  expect(await screen.findByPlaceholderText("搜索故障或跳转页面")).toBeInTheDocument();
});

test("placeholder pages show empty next step without claiming load failure", async () => {
  mockLoggedIn();

  render(
    <MemoryRouter initialEntries={["/incidents"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText("当前没有未认领故障。把状态改成全部，可以查看已认领和已解决的记录。")).toBeInTheDocument();
  expect(screen.queryByText("故障列表加载失败。检查网络后重试，或回到值班台看待办。")).not.toBeInTheDocument();
});

test("restores admin role from /me when sessionStorage is empty", async () => {
  mockLoggedIn(adminUser);

  render(
    <MemoryRouter initialEntries={["/settings"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByRole("heading", { name: "设置" })).toBeInTheDocument();
  expect(await screen.findByRole("button", { name: "服务与路由" })).toBeInTheDocument();
  expect(screen.queryByText("你没有权限修改设置。请联系管理员完成用户、单点登录或静默配置。")).not.toBeInTheDocument();
  expect(screen.queryByText("设置加载失败。检查网络后重试，或请管理员确认配置接口可用。")).not.toBeInTheDocument();
});

test("member settings actions show a no-permission next step", async () => {
  mockLoggedIn(memberUser);

  render(
    <MemoryRouter initialEntries={["/settings"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText("你没有权限修改设置。请联系管理员完成用户、单点登录或静默配置。")).toBeInTheDocument();
});

test("logs out and returns to the login page", async () => {
  const user = userEvent.setup();
  let loggedIn = true;
  mockFetch((input, init) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/logout") && init?.method === "POST") {
      loggedIn = false;
      return new Response(null, { status: 204 });
    }
    if (url.includes("/api/v1/me")) {
      return loggedIn ? jsonResponse(200, adminUser) : jsonResponse(401, { error: "unauthorized" });
    }
    if (url.includes("/overrides")) {
      return jsonResponse(200, []);
    }
    if (url.includes("/oncall")) {
      return jsonResponse(400, { error: "invalid_schedule" });
    }
    if (url.includes("/api/v1/stats/overview")) {
      return jsonResponse(200, {
        alert_count: 0,
        incident_count: 0,
        noise_reduction: 0,
        mtta_seconds: 0,
        mttr_seconds: 0,
        ack_rate: 0,
        escalate_rate: 0,
        auto_resolve_rate: 0,
        top_fingerprints: [],
        user_stats: [],
      });
    }
    if (
      url.includes("/api/v1/incidents") ||
      url.includes("/api/v1/schedules") ||
      url.includes("/api/v1/users") ||
      url.includes("/api/v1/services") ||
      url.includes("/api/v1/integrations") ||
      url.includes("/api/v1/channels") ||
      url.includes("/api/v1/silences") ||
      url.includes("/api/v1/escalation-policies") ||
      url.includes("/api/v1/teams")
    ) {
      return emptyList();
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "值班台" });
  await user.click(screen.getAllByRole("button", { name: "退出登录" })[0]);
  expect(await screen.findByRole("heading", { name: "登录 EasyOncall" })).toBeInTheDocument();
  expect(sessionStorage.getItem("easy-oncall-user")).toBeNull();
});

test("login page introduces the product and keeps the form available", async () => {
  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByRole("heading", { name: "登录 EasyOncall" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "收敛告警，加快恢复。" })).toBeInTheDocument();
  expect(screen.getByText("告警收敛")).toBeInTheDocument();
  expect(screen.getByLabelText("用户名")).toBeInTheDocument();
  expect(screen.getByLabelText("密码")).toBeInTheDocument();
});

test("login page can switch to English", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "登录 EasyOncall" });
  await user.click(screen.getByRole("button", { name: "EN" }));
  expect(await screen.findByRole("heading", { name: "Sign in to EasyOncall" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "Fewer alerts. Faster recovery." })).toBeInTheDocument();
  expect(screen.getByLabelText("Username")).toBeInTheDocument();
});

test("theme toggle persists dark mode", async () => {
  const user = userEvent.setup();
  mockLoggedIn();

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "值班台" });
  expect(document.documentElement.classList.contains("dark")).toBe(true);
  await user.click(screen.getByRole("button", { name: "切换到浅色" }));
  await waitFor(() => {
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });
  expect(localStorage.getItem("easy-oncall-theme")).toBe("light");
});
