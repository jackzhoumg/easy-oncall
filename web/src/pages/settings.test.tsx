import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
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

const fullKey = "eoc_live_full_secret_key_9f3a";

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

test("one-time integration key stays visible after switching settings sections until dismissed", async () => {
  const user = userEvent.setup();
  let integrations: unknown[] = [];

  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/integrations") && init?.method === "POST") {
      const created = {
        id: "int-1",
        name: "prod-webhook",
        type: "webhook",
        key: fullKey,
        key_suffix: "9f3a",
        enabled: true,
      };
      integrations = [created];
      return jsonResponse(200, created);
    }
    if (url.includes("/api/v1/integrations")) {
      return listResponse(integrations);
    }
    if (url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, {
        platform_token: "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
        wecom_callback_path:
          "/api/v1/callbacks/wecom?platform_token=aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
        feishu_callback_path:
          "/api/v1/callbacks/feishu?platform_token=aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
      });
    }
    if (
      url.includes("/api/v1/services") ||
      url.includes("/api/v1/channels") ||
      url.includes("/api/v1/users") ||
      url.includes("/api/v1/silences") ||
      url.includes("/api/v1/escalation-policies")
    ) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSettings();
  expect(await screen.findByRole("heading", { name: "接入" })).toBeInTheDocument();
  await user.type(screen.getByLabelText("名称"), "prod-webhook");
  await user.click(screen.getByRole("button", { name: "添加接入" }));

  expect(await screen.findByText(fullKey)).toBeInTheDocument();
  expect(screen.getByText("接入密钥只显示这一次")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "通知渠道" }));
  expect(screen.queryByText(fullKey)).not.toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "接入" }));
  expect(await screen.findByText(fullKey)).toBeInTheDocument();
  expect(screen.getByText(/密钥 ••••9f3a/)).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "关闭密钥" }));
  expect(screen.queryByText(fullKey)).not.toBeInTheDocument();
  expect(screen.getByText(/密钥 ••••9f3a/)).toBeInTheDocument();
});

test("shows alertmanager ingest url and one-time key guidance", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, {
        platform_token: "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
        wecom_callback_path:
          "/api/v1/callbacks/wecom?platform_token=aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
        feishu_callback_path:
          "/api/v1/callbacks/feishu?platform_token=aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
      });
    }
    if (
      url.includes("/api/v1/integrations") ||
      url.includes("/api/v1/services") ||
      url.includes("/api/v1/channels") ||
      url.includes("/api/v1/users") ||
      url.includes("/api/v1/silences") ||
      url.includes("/api/v1/escalation-policies")
    ) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSettings();
  expect(await screen.findByText(/POST \/api\/v1\/integrations\/\{key\}\/alertmanager/)).toBeInTheDocument();
  expect(screen.getByText(/一次性密钥只在下方提示里显示一次/)).toBeInTheDocument();
});
