import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { IncidentsPage } from "./incidents";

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

function renderIncidents(path = "/incidents") {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <IncidentsPage />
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

test("explains user directory failure and retry on the incidents page", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) return jsonResponse(500, { error: "internal_error" });
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/incidents/inc-1")) {
      return jsonResponse(200, {
        id: "inc-1",
        title: "HighError",
        status: "Triggered",
        severity: "P1",
        version: 1,
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [
          {
            id: "inc-1",
            title: "HighError",
            status: "Triggered",
            severity: "P1",
            version: 1,
          },
        ],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents();
  expect(await screen.findByText("HighError")).toBeInTheDocument();
  expect(await screen.findByText("用户列表加载失败")).toBeInTheDocument();
  expect(screen.getByText("检查网络后重试。故障仍可处理；转交前请先刷新用户列表。")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  expect(screen.queryByText("故障列表加载失败")).not.toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(within(drawer).getByText("用户列表加载失败")).toBeInTheDocument();
  expect(within(drawer).getByText("检查网络后重试。故障仍可处理；转交前请先刷新用户列表。")).toBeInTheDocument();
  expect(within(drawer).getByRole("button", { name: "重试" })).toBeInTheDocument();
});
