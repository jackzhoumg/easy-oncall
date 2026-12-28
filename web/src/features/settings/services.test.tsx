import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { ServicesPanel } from "@/features/settings/services";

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

function listResponse(items: unknown[]) {
  return jsonResponse(200, { items, page: 1, page_size: 100, total: items.length });
}

function renderServices() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ServicesPanel />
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

test("service load failure does not show empty-list guidance", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/services")) {
      return jsonResponse(500, { error: "load_failed" });
    }
    if (url.includes("/api/v1/escalation-policies")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderServices();
  expect(await screen.findByText("服务加载失败")).toBeInTheDocument();
  expect(screen.queryByText("还没有业务服务")).not.toBeInTheDocument();
});

test("successful empty service list shows the next step", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/services") || url.includes("/api/v1/escalation-policies")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderServices();
  expect(await screen.findByText("还没有业务服务")).toBeInTheDocument();
  expect(screen.queryByText("服务加载失败")).not.toBeInTheDocument();
});
