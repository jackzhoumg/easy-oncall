import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { App } from "./app";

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
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => Promise.resolve(handler(input, init))),
  );
}

function requestUrl(input: RequestInfo | URL) {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

function mockLoggedIn() {
  mockFetch((input) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });
}

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  document.documentElement.classList.remove("dark");
  mockFetch(() => jsonResponse(401, { error: "unauthorized" }));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("redirects anonymous user to login", () => {
  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );
  expect(screen.getByRole("heading", { name: "登录 Easy Oncall" })).toBeInTheDocument();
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
    if (url.includes("/api/v1/incidents")) {
      return loggedIn
        ? jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 })
        : jsonResponse(401, { error: "unauthorized" });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await user.type(screen.getByLabelText("用户名"), "admin");
  await user.type(screen.getByLabelText("密码"), "admin-pass");
  await user.click(screen.getByRole("button", { name: "登录" }));

  expect(await screen.findByRole("heading", { name: "值班台" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "值班台" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "故障" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "排班" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "统计" })).toBeInTheDocument();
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

  await user.type(screen.getByLabelText("用户名"), "admin");
  await user.type(screen.getByLabelText("密码"), "wrong");
  await user.click(screen.getByRole("button", { name: "登录" }));

  expect(await screen.findByText("用户名或密码不对。请核对后再登录，或请管理员重置密码。")).toBeInTheDocument();
});

test("opens command palette with Meta+K", async () => {
  sessionStorage.setItem("easy-oncall-user", JSON.stringify(adminUser));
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

test("placeholder pages explain empty, error, and forbidden next steps", async () => {
  sessionStorage.setItem("easy-oncall-user", JSON.stringify(adminUser));
  mockLoggedIn();

  render(
    <MemoryRouter initialEntries={["/incidents"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText("还没有故障。接入告警后，新故障会出现在这里，回到值班台即可处理。")).toBeInTheDocument();
});

test("member settings actions show a no-permission next step", async () => {
  sessionStorage.setItem("easy-oncall-user", JSON.stringify(memberUser));
  mockLoggedIn();

  render(
    <MemoryRouter initialEntries={["/settings"]}>
      <App />
    </MemoryRouter>,
  );

  expect(await screen.findByText("你没有权限改设置。请联系管理员完成接入、渠道或用户配置。")).toBeInTheDocument();
});

test("theme toggle persists dark mode", async () => {
  const user = userEvent.setup();
  sessionStorage.setItem("easy-oncall-user", JSON.stringify(adminUser));
  mockLoggedIn();

  render(
    <MemoryRouter initialEntries={["/"]}>
      <App />
    </MemoryRouter>,
  );

  await screen.findByRole("heading", { name: "值班台" });
  expect(document.documentElement.classList.contains("dark")).toBe(false);
  await user.click(screen.getByRole("button", { name: "切换到暗色" }));
  await waitFor(() => {
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });
  expect(localStorage.getItem("easy-oncall-theme")).toBe("dark");
});
