import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { ChannelsPanel } from "@/features/settings/channels";

const fetchMock = vi.fn();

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

function renderChannels() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ChannelsPanel isAdmin />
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

const callbackToken = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899";

test("requires wecom app callback secrets and shows callback urls", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, {
        platform_token: callbackToken,
        wecom_callback_path: `/api/v1/callbacks/wecom?platform_token=${callbackToken}`,
        feishu_callback_path: `/api/v1/callbacks/feishu?platform_token=${callbackToken}`,
      });
    }
    if (url.includes("/api/v1/channels")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  const user = userEvent.setup();
  renderChannels();
  expect(await screen.findByText(`/api/v1/callbacks/wecom?platform_token=${callbackToken}`)).toBeInTheDocument();
  expect(screen.getByText(`/api/v1/callbacks/feishu?platform_token=${callbackToken}`)).toBeInTheDocument();
  expect(screen.queryByText(/platform_token=平台回调令牌/)).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "新建渠道" }));
  await user.selectOptions(screen.getByLabelText("类型"), "wecom_app");
  expect(screen.getByLabelText("Token")).toBeRequired();
  expect(screen.getByLabelText("EncodingAESKey")).toBeRequired();
});

test("shows only the secret suffix in the channel list", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, {
        platform_token: callbackToken,
        wecom_callback_path: `/api/v1/callbacks/wecom?platform_token=${callbackToken}`,
        feishu_callback_path: `/api/v1/callbacks/feishu?platform_token=${callbackToken}`,
      });
    }
    if (url.includes("/api/v1/channels")) {
      return jsonResponse(200, {
        items: [{ id: "ch-1", name: "值班群", type: "wecom_bot", secret_suffix: "9f3a", enabled: true }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderChannels();
  expect(await screen.findByText("值班群")).toBeInTheDocument();
  expect(screen.getByText(/密钥 ••••9f3a/)).toBeInTheDocument();
  expect(screen.queryByText(/https:\/\//)).not.toBeInTheDocument();
});

test("channel test treats HTTP 200 with ok false as failure", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/test") && init?.method === "POST") {
      return jsonResponse(200, { ok: false, error: "webhook rejected" });
    }
    if (url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, {
        platform_token: callbackToken,
        wecom_callback_path: `/api/v1/callbacks/wecom?platform_token=${callbackToken}`,
        feishu_callback_path: `/api/v1/callbacks/feishu?platform_token=${callbackToken}`,
      });
    }
    if (url.includes("/api/v1/channels")) {
      return jsonResponse(200, {
        items: [{ id: "ch-1", name: "值班群", type: "wecom_bot", secret_suffix: "9f3a", enabled: true }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderChannels();
  await screen.findByText("值班群");
  await user.click(screen.getByRole("button", { name: "测试通知" }));
  expect(await screen.findByText("测试通知失败")).toBeInTheDocument();
  expect(screen.getByText(/webhook rejected/)).toBeInTheDocument();
  expect(screen.queryByText("测试通知成功")).not.toBeInTheDocument();
});

test("channel test shows success only when ok is true", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/test") && init?.method === "POST") {
      return jsonResponse(200, { ok: true });
    }
    if (url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, {
        platform_token: callbackToken,
        wecom_callback_path: `/api/v1/callbacks/wecom?platform_token=${callbackToken}`,
        feishu_callback_path: `/api/v1/callbacks/feishu?platform_token=${callbackToken}`,
      });
    }
    if (url.includes("/api/v1/channels")) {
      return jsonResponse(200, {
        items: [{ id: "ch-1", name: "值班群", type: "wecom_bot", secret_suffix: "9f3a", enabled: true }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderChannels();
  await screen.findByText("值班群");
  await user.click(screen.getByRole("button", { name: "测试通知" }));
  expect(await screen.findByText("测试通知成功")).toBeInTheDocument();
});
