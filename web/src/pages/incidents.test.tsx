import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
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

function listIncident(id: string, title: string, extras: Record<string, unknown> = {}) {
  return {
    id,
    title,
    status: "Triggered",
    severity: "P1",
    version: 1,
    ...extras,
  };
}

test("acks the open drawer incident with A even when it is not on the current list", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, { id: url.includes("inc-hidden") ? "inc-hidden" : "inc-visible", status: "Acknowledged", version: 2 });
    }
    if (url.includes("/api/v1/incidents/inc-hidden")) {
      return jsonResponse(200, {
        ...listIncident("inc-hidden", "HiddenOffPage", { version: 4 }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents/inc-visible")) {
      return jsonResponse(200, {
        ...listIncident("inc-visible", "VisibleOnPage"),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-visible", "VisibleOnPage")],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents("/incidents?incident=inc-hidden");
  expect(await screen.findByText("VisibleOnPage")).toBeInTheDocument();
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  expect(await screen.findByText("HiddenOffPage")).toBeInTheDocument();

  await userEvent.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-hidden/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-visible/ack", expect.anything());
});

test("resolves the open drawer incident with R even when it is not on the current list", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/resolve") && init?.method === "POST") {
      return jsonResponse(200, { id: url.includes("inc-hidden") ? "inc-hidden" : "inc-visible", status: "Resolved", version: 2 });
    }
    if (url.includes("/api/v1/incidents/inc-hidden")) {
      return jsonResponse(200, {
        ...listIncident("inc-hidden", "HiddenOffPage", { version: 4 }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents/inc-visible")) {
      return jsonResponse(200, {
        ...listIncident("inc-visible", "VisibleOnPage"),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-visible", "VisibleOnPage")],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents("/incidents?incident=inc-hidden");
  expect(await screen.findByText("VisibleOnPage")).toBeInTheDocument();
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  expect(await screen.findByText("HiddenOffPage")).toBeInTheDocument();

  await userEvent.keyboard("r");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-hidden/resolve", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-visible/resolve", expect.anything());
});

test("explains service list failure and retry on the incidents page", async () => {
  let servicesCalls = 0;
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      servicesCalls += 1;
      if (servicesCalls === 1) return jsonResponse(500, { error: "internal_error" });
      return jsonResponse(200, {
        items: [{ id: "svc-1", name: "checkout" }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-1", "HighError")],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents();
  expect(await screen.findByText("HighError")).toBeInTheDocument();
  expect(await screen.findByText("服务列表加载失败")).toBeInTheDocument();
  expect(screen.getByText("检查网络后重试。故障仍可处理；按服务筛选前请先刷新服务列表。")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  expect(screen.queryByText("故障列表加载失败")).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "认领" })).toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: "重试" }));
  expect(await screen.findByRole("option", { name: "checkout" })).toBeInTheDocument();
  expect(screen.queryByText("服务列表加载失败")).not.toBeInTheDocument();
});

function mockIncidentsPage(handler?: (url: string, init?: RequestInit) => Response | Promise<Response | null> | null) {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    const override = handler ? await handler(url, init) : null;
    if (override) return override;
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    return jsonResponse(404, { error: "not_found" });
  });
}

test("shows drawer-open hotkey ack failure inside the drawer", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
      return jsonResponse(200, {
        ...listIncident("inc-1", "HighError"),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-1", "HighError")],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return null;
  });

  renderIncidents();
  expect(await screen.findByText("HighError")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(drawer).findByText("HighError")).toBeInTheDocument();

  await user.keyboard("a");
  expect(await within(drawer).findByText("处理失败")).toBeInTheDocument();
  expect(within(drawer).getByText("刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
});

test("clears incidents-page action failure when closing the drawer", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
      return jsonResponse(200, {
        ...listIncident("inc-1", "HighError"),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-1", "HighError")],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return null;
  });

  renderIncidents();
  expect(await screen.findByText("HighError")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(drawer).findByText("HighError")).toBeInTheDocument();

  await user.keyboard("a");
  expect(await within(drawer).findByText("处理失败")).toBeInTheDocument();

  await user.click(within(drawer).getByRole("button", { name: "关闭详情" }));
  expect(screen.queryByRole("dialog", { name: "故障详情" })).not.toBeInTheDocument();
  await waitFor(() => {
    expect(screen.queryByText("处理失败")).not.toBeInTheDocument();
  });
});

test("clears incidents-page action failure when opening another incident", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
      return jsonResponse(200, {
        ...listIncident("inc-1", "HighError"),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents/inc-2") && !url.includes("/ack")) {
      return jsonResponse(200, {
        ...listIncident("inc-2", "DiskFull", { severity: "P2" }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-1", "HighError"), listIncident("inc-2", "DiskFull", { severity: "P2" })],
        page: 1,
        page_size: 20,
        total: 2,
      });
    }
    return null;
  });

  renderIncidents();
  expect(await screen.findByText("HighError")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "HighError" }));
  const firstDrawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(firstDrawer).findByText("HighError")).toBeInTheDocument();

  await user.keyboard("a");
  expect(await within(firstDrawer).findByText("处理失败")).toBeInTheDocument();

  await user.click(within(firstDrawer).getByRole("button", { name: "关闭详情" }));
  await user.click(screen.getByRole("button", { name: "DiskFull" }));
  const secondDrawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(secondDrawer).findByText("DiskFull")).toBeInTheDocument();
  await waitFor(() => {
    expect(screen.queryByText("处理失败")).not.toBeInTheDocument();
  });
});
