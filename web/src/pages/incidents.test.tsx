import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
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
  expect(screen.getByText("请检查网络后重试。故障仍可处理；转交前请先刷新用户列表。")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  expect(screen.queryByText("故障列表加载失败")).not.toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(within(drawer).getByText("用户列表加载失败")).toBeInTheDocument();
  expect(within(drawer).getByText("请检查网络后重试。故障仍可处理；转交前请先刷新用户列表。")).toBeInTheDocument();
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
  let servicesFail = true;
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      if (servicesFail) return jsonResponse(500, { error: "internal_error" });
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
  expect(screen.getByText("请检查网络后重试。故障仍可处理；按服务筛选前请先刷新服务列表。")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  expect(screen.queryByText("故障列表加载失败")).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "认领" })).toBeInTheDocument();

  servicesFail = false;
  await userEvent.click(screen.getByRole("button", { name: "重试" }));
  expect((await screen.findAllByRole("option", { name: "checkout" })).length).toBeGreaterThan(0);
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
  expect(within(drawer).getByText("请刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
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

function listQueryParam(url: string, key: string) {
  const query = url.includes("?") ? url.slice(url.indexOf("?") + 1) : "";
  return new URLSearchParams(query).get(key);
}

test("acks the first incident on the new page after paging", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, { id: url.includes("inc-page2") ? "inc-page2" : "inc-page1", status: "Acknowledged", version: 2 });
    }
    if (url.includes("/api/v1/incidents") && !url.includes("/incidents/inc-")) {
      const page = listQueryParam(url, "page") ?? "1";
      const item =
        page === "2" ? listIncident("inc-page2", "SecondPageIncident") : listIncident("inc-page1", "FirstPageIncident");
      return jsonResponse(200, {
        items: [item],
        page: Number(page),
        page_size: 20,
        total: 21,
      });
    }
    return null;
  });

  renderIncidents();
  expect(await screen.findByText("FirstPageIncident")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "下一页" }));
  expect(await screen.findByText("SecondPageIncident")).toBeInTheDocument();
  expect(screen.queryByText("FirstPageIncident")).not.toBeInTheDocument();

  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-page2/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-page1/ack", expect.anything());
});

test("acks the first incident on the new list after changing a filter", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, { id: url.includes("inc-p2") ? "inc-p2" : "inc-p1", status: "Acknowledged", version: 2 });
    }
    if (url.includes("/api/v1/incidents") && !url.includes("/incidents/inc-")) {
      const severity = listQueryParam(url, "severity");
      const item =
        severity === "P2"
          ? listIncident("inc-p2", "FilteredP2Incident", { severity: "P2" })
          : listIncident("inc-p1", "UnfilteredP1Incident");
      return jsonResponse(200, {
        items: [item],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return null;
  });

  renderIncidents();
  expect(await screen.findByText("UnfilteredP1Incident")).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText("级别"), "P2");
  expect(await screen.findByText("FilteredP2Incident")).toBeInTheDocument();
  expect(screen.queryByText("UnfilteredP1Incident")).not.toBeInTheDocument();
  (screen.getByLabelText("级别") as HTMLSelectElement).blur();

  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-p2/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-p1/ack", expect.anything());
});

test("acks a current-list incident after closing a drawer whose incident is not on the list", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, {
        id: url.includes("inc-hidden") ? "inc-hidden" : "inc-visible",
        status: "Acknowledged",
        version: 2,
      });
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
    return null;
  });

  renderIncidents("/incidents?incident=inc-hidden");
  expect(await screen.findByText("VisibleOnPage")).toBeInTheDocument();
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await screen.findByText("HiddenOffPage")).toBeInTheDocument();

  await user.click(within(drawer).getByRole("button", { name: "关闭详情" }));
  expect(screen.queryByRole("dialog", { name: "故障详情" })).not.toBeInTheDocument();

  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-visible/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-hidden/ack", expect.anything());
});

test("keeps A on the open off-list drawer incident after the list changes", async () => {
  const user = userEvent.setup();
  mockIncidentsPage(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, {
        id: url.includes("inc-hidden") ? "inc-hidden" : "inc-visible-p2",
        status: "Acknowledged",
        version: 2,
      });
    }
    if (url.includes("/api/v1/incidents/inc-hidden")) {
      return jsonResponse(200, {
        ...listIncident("inc-hidden", "HiddenOffFilter", { version: 4, severity: "P3" }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents") && !url.includes("/incidents/inc-")) {
      const severity = listQueryParam(url, "severity");
      const item =
        severity === "P2"
          ? listIncident("inc-visible-p2", "VisibleAfterFilter", { severity: "P2" })
          : listIncident("inc-visible-p1", "VisibleBeforeFilter");
      return jsonResponse(200, {
        items: [item],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return null;
  });

  renderIncidents("/incidents?incident=inc-hidden");
  expect(await screen.findByText("VisibleBeforeFilter")).toBeInTheDocument();
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  expect(await screen.findByText("HiddenOffFilter")).toBeInTheDocument();

  await user.selectOptions(screen.getByLabelText("级别"), "P2");
  expect(await screen.findByText("VisibleAfterFilter")).toBeInTheDocument();
  expect(screen.getByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  (screen.getByLabelText("级别") as HTMLSelectElement).blur();

  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-hidden/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-visible-p2/ack", expect.anything());
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-visible-p1/ack", expect.anything());
});

test("creates a manual incident from the incidents page", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users") || url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, {
        items: [{ id: "svc-1", name: "checkout" }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    if (url === "/api/v1/incidents" && init?.method === "POST") {
      return jsonResponse(201, listIncident("inc-new", "manual outage"));
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents();
  await user.click(await screen.findByRole("button", { name: "创建故障" }));
  await user.type(await screen.findByLabelText("故障标题"), "manual outage");
  await user.selectOptions(screen.getByLabelText("创建服务"), "svc-1");
  await user.click(screen.getByRole("button", { name: "创建故障" }));
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/incidents",
      expect.objectContaining({ method: "POST" }),
    );
  });
  const createCall = fetchMock.mock.calls.find(
    ([input, init]) => requestUrl(input) === "/api/v1/incidents" && init?.method === "POST",
  );
  const payload = JSON.parse(String(createCall?.[1]?.body ?? "{}")) as { idempotency_key?: string };
  expect(payload.idempotency_key).toBeTruthy();
});

test("refreshes the incident list so a new incident appears without a manual reload", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  let showNew = false;
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users") || url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/incidents")) {
      const items = showNew ? [listIncident("inc-new", "FreshListAlert")] : [];
      return jsonResponse(200, { items, page: 1, page_size: 20, total: items.length });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents();
  expect(await screen.findByText("空列表")).toBeInTheDocument();
  showNew = true;
  await vi.advanceTimersByTimeAsync(5000);
  expect(await screen.findByText("FreshListAlert")).toBeInTheDocument();
  vi.useRealTimers();
});

test("reassigns an incident to a schedule from the drawer", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [{ id: "user-alice", display_name: "Alice", username: "alice", role: "member" }], page: 1, page_size: 100, total: 1 });
    }
    if (url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [{ id: "sch-1", name: "primary" }], page: 1, page_size: 100, total: 1 });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/reassign") && init?.method === "POST") {
      return jsonResponse(200, listIncident("inc-1", "HighError", { status: "Acknowledged", version: 2 }));
    }
    if (url.includes("/api/v1/incidents/inc-1")) {
      return jsonResponse(200, {
        ...listIncident("inc-1", "HighError", { status: "Acknowledged" }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, {
        items: [listIncident("inc-1", "HighError", { status: "Acknowledged" })],
        page: 1,
        page_size: 20,
        total: 1,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderIncidents("/incidents?incident=inc-1");
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  await user.selectOptions(await within(drawer).findByLabelText("转交给排班"), "sch-1");
  await user.click(within(drawer).getByRole("button", { name: "转交给排班" }));
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/reassign", expect.anything());
  });
});

test("opens the incident workspace page with duration, assignee and grouped alerts", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, {
        items: [{ id: "user-alice", username: "alice", role: "member", display_name: "Alice" }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, { items: [{ id: "svc-1", name: "checkout" }], page: 1, page_size: 100, total: 1 });
    }
    if (url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/api/v1/incidents/inc-1")) {
      return jsonResponse(200, {
        ...listIncident("inc-1", "HighError", {
          service_id: "svc-1",
          assignee_id: "user-alice",
          created_at: "2026-12-30T00:00:00Z",
          status: "Acknowledged",
        }),
        events: [{ id: "ev-1", source: "system", action: "notified", created_at: "2026-12-30T00:01:00Z" }],
        alerts: [
          { id: "a1", fingerprint: "fp-1", title: "HighError", severity: "P1", status: "firing" },
          { id: "a2", fingerprint: "fp-1", title: "HighError", severity: "P1", status: "firing" },
        ],
        recommendations: [{ id: "kb-1", title: "先看错误率", body: "检查 checkout 5xx", matchers: {} }],
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const { IncidentDetailPage } = await import("./incident-detail");
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/incidents/inc-1"]}>
        <Routes>
          <Route path="/incidents/:id" element={<IncidentDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

  expect(await screen.findByRole("heading", { name: "HighError" })).toBeInTheDocument();
  expect(await screen.findByText("checkout")).toBeInTheDocument();
  expect(screen.getByText("处理人").closest("div")?.textContent).toContain("Alice");
  expect(screen.getByText("已通知")).toBeInTheDocument();
  expect(screen.getByText(/2 条/)).toBeInTheDocument();
  expect(screen.getByText("先看错误率")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "解决" })).toBeInTheDocument();
});
