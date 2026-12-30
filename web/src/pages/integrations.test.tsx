import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { IntegrationsPage } from "@/pages/integrations";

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

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("integrations page shows sources and channels without an all filter", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/integrations")) {
      return jsonResponse(200, {
        items: [
          {
            id: "int-1",
            name: "hook",
            type: "webhook",
            source: "webhook",
            key_suffix: "ab12",
            enabled: true,
            waiting_first_event: true,
          },
        ],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [{ id: "svc-1", name: "payment" }], page: 1, page_size: 100, total: 1 });
    }
    if (url.includes("/api/v1/channels") || url.includes("/api/v1/settings/callback")) {
      return jsonResponse(200, url.includes("callback")
        ? { platform_token: "token", wecom_callback_path: "/wecom", feishu_callback_path: "/feishu" }
        : { items: [], page: 1, page_size: 100, total: 0 });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <IntegrationsPage isAdmin />
      </MemoryRouter>
    </QueryClientProvider>,
  );

  expect(await screen.findByRole("heading", { name: "集成中心" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "全部" })).not.toBeInTheDocument();
  expect(screen.getByText("Alertmanager")).toBeInTheDocument();
  expect(await screen.findByText("hook")).toBeInTheDocument();
  expect(screen.getByText("等待第一条事件")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "通知渠道" })).toBeInTheDocument();
});
