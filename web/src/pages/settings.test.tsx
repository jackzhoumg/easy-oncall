import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { SettingsPage } from "@/pages/settings";

const fetchMock = vi.fn();

const adminUser = {
  id: "user-admin",
  username: "admin",
  role: "admin",
  display_name: "Admin",
};

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function requestUrl(input: RequestInfo | URL) {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

function listResponse(items: unknown[]) {
  return jsonResponse(200, { items, page: 1, page_size: 100, total: items.length });
}

function renderSettings() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <SettingsPage user={adminUser} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("settings keeps users and routing, and points alert sources to the integration center", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (
      url.includes("/api/v1/services") ||
      url.includes("/api/v1/users") ||
      url.includes("/api/v1/silences") ||
      url.includes("/api/v1/escalation-policies")
    ) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSettings();
  expect(await screen.findByRole("heading", { name: "设置" })).toBeInTheDocument();
  expect(screen.getByText(/告警源和通知渠道请到集成中心/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "服务与路由" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "接入" })).not.toBeInTheDocument();
});
