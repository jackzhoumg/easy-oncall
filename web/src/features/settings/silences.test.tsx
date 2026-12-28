import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { SilencesPanel } from "@/features/settings/silences";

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

function renderSilences() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <SilencesPanel />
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

test("silence load failure does not show empty-list guidance", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/silences")) {
      return jsonResponse(500, { error: "load_failed" });
    }
    if (url.includes("/api/v1/services")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSilences();
  expect(await screen.findByText("静默加载失败")).toBeInTheDocument();
  expect(screen.queryByText("还没有静默规则")).not.toBeInTheDocument();
});

test("successful empty silence list shows the next step", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/silences") || url.includes("/api/v1/services")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSilences();
  expect(await screen.findByText("还没有静默规则")).toBeInTheDocument();
  expect(screen.queryByText("静默加载失败")).not.toBeInTheDocument();
});
