import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { IncidentList } from "./list";

const fetchMock = vi.fn();

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function renderWithQuery(ui: React.ReactElement) {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  fetchMock.mockReset();
  fetchMock.mockImplementation(async () => jsonResponse(200, { id: "inc-1", status: "Acknowledged", version: 2 }));
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("acks incident from the row without opening drawer", async () => {
  renderWithQuery(<IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1" }]} />);
  await userEvent.click(screen.getByRole("button", { name: "认领" }));
  expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/ack", expect.anything());
});

test("shows snooze only for acknowledged incidents", () => {
  renderWithQuery(
    <IncidentList
      items={[
        { id: "inc-1", title: "HighError", status: "Triggered", severity: "P1" },
        { id: "inc-2", title: "DiskFull", status: "Acknowledged", severity: "P2" },
      ]}
    />,
  );
  expect(screen.getAllByRole("button", { name: "延时" })).toHaveLength(1);
});

test("resolves incident from the row without opening drawer", async () => {
  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 3 }]} />,
  );
  await userEvent.click(screen.getByRole("button", { name: "解决" }));
  expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/resolve", expect.anything());
  expect(screen.queryByRole("dialog", { name: "故障详情" })).not.toBeInTheDocument();
});

test("unacks an acknowledged incident from the row", async () => {
  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Acknowledged", severity: "P1", version: 2 }]} />,
  );
  await userEvent.click(screen.getByRole("button", { name: "取消认领" }));
  expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/unack", expect.anything());
});

test("shows unclaimed, no-notify, and monitor recovered labels", () => {
  renderWithQuery(
    <IncidentList
      items={[
        {
          id: "inc-1",
          title: "HighError",
          status: "Triggered",
          severity: "P1",
          unclaimed: true,
          no_notify_target: true,
          monitor_recovered: true,
        },
      ]}
    />,
  );
  expect(screen.getByText("待认领")).toBeInTheDocument();
  expect(screen.getByText("没有可通知对象")).toBeInTheDocument();
  expect(screen.getByText("监控已恢复")).toBeInTheDocument();
});

test("shows occurrence count for aggregated incidents", () => {
  renderWithQuery(
    <IncidentList
      items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", occurrence_count: 4 }]}
    />,
  );
  expect(screen.getByText("重复 4")).toBeInTheDocument();
});

test("opens the detail drawer from a row", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack") && !url.includes("/resolve")) {
      return jsonResponse(200, {
        id: "inc-1",
        title: "HighError",
        status: "Triggered",
        severity: "P1",
        version: 1,
        events: [{ id: "evt-1", action: "create", source: "ui", created_at: "2026-12-28T01:00:00Z", detail: {} }],
        alerts: [{ id: "al-1", title: "HighError", severity: "P1", status: "firing", fingerprint: "fp-1" }],
      });
    }
    return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
  });

  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]} />,
  );
  await userEvent.click(screen.getByRole("button", { name: "HighError" }));
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  expect(await screen.findByText("时间线")).toBeInTheDocument();
  expect(screen.getByText("关联告警")).toBeInTheDocument();
});

test("acks the focused incident with keyboard A", async () => {
  const user = userEvent.setup();
  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]} />,
  );
  screen.getByRole("row", { name: /HighError/ }).focus();
  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/ack", expect.anything());
  });
});

test("does not ack the first row when focusedId is missing from the current list", async () => {
  const user = userEvent.setup();
  renderWithQuery(
    <IncidentList
      items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]}
      focusedId="inc-missing"
      onFocusId={() => {}}
    />,
  );
  await user.keyboard("a");
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-1/ack", expect.anything());
});

test("shows action failure and retry next step when row ack fails", async () => {
  fetchMock.mockImplementation(async () => jsonResponse(500, { error: "internal_error" }));
  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]} />,
  );
  await userEvent.click(screen.getByRole("button", { name: "认领" }));
  expect(await screen.findByText("处理失败")).toBeInTheDocument();
  expect(screen.getByText("请刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
  expect(screen.queryByText("故障列表加载失败。检查网络后重试，或回到值班台看待办。")).not.toBeInTheDocument();
});

test("shows drawer action failure without reusing list-load copy", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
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
    return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
  });

  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]} />,
  );
  await userEvent.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  await userEvent.click(within(drawer).getByRole("button", { name: "认领" }));
  expect(await within(drawer).findByText("处理失败")).toBeInTheDocument();
  expect(within(drawer).getByText("请刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
  expect(within(drawer).queryByText("故障列表加载失败。检查网络后重试，或回到值班台看待办。")).not.toBeInTheDocument();
});

test("explains user directory failure in the drawer reassignment area", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (url.includes("/api/v1/users")) return jsonResponse(500, { error: "internal_error" });
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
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
    return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
  });

  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]} />,
  );
  await userEvent.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(drawer).findByText("用户列表加载失败")).toBeInTheDocument();
  expect(within(drawer).getByText("请检查网络后重试。故障仍可处理；转交前请先刷新用户列表。")).toBeInTheDocument();
  expect(within(drawer).getByRole("button", { name: "重试" })).toBeInTheDocument();
});

test("clears drawer action failure when opening another incident", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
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
    if (url.includes("/api/v1/incidents/inc-2") && !url.includes("/ack")) {
      return jsonResponse(200, {
        id: "inc-2",
        title: "DiskFull",
        status: "Triggered",
        severity: "P2",
        version: 1,
        events: [],
        alerts: [],
      });
    }
    return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
  });

  renderWithQuery(
    <IncidentList
      items={[
        { id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 },
        { id: "inc-2", title: "DiskFull", status: "Triggered", severity: "P2", version: 1 },
      ]}
    />,
  );

  await userEvent.click(screen.getByRole("button", { name: "HighError" }));
  const firstDrawer = await screen.findByRole("dialog", { name: "故障详情" });
  await userEvent.click(within(firstDrawer).getByRole("button", { name: "认领" }));
  expect(await within(firstDrawer).findByText("处理失败")).toBeInTheDocument();

  await userEvent.click(within(firstDrawer).getByRole("button", { name: "关闭详情" }));
  expect(screen.queryByRole("dialog", { name: "故障详情" })).not.toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: "DiskFull" }));
  const secondDrawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(secondDrawer).findByText("DiskFull")).toBeInTheDocument();
  expect(within(secondDrawer).queryByText("处理失败")).not.toBeInTheDocument();
});

test("clears list action failure when focusing another row", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async () => jsonResponse(500, { error: "internal_error" }));
  renderWithQuery(
    <IncidentList
      items={[
        { id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 },
        { id: "inc-2", title: "DiskFull", status: "Triggered", severity: "P2", version: 1 },
      ]}
    />,
  );

  await user.click(screen.getAllByRole("button", { name: "认领" })[0]);
  expect(await screen.findByText("处理失败")).toBeInTheDocument();

  await user.click(screen.getByRole("row", { name: /DiskFull/ }));
  await waitFor(() => {
    expect(screen.queryByText("处理失败")).not.toBeInTheDocument();
  });
});

test("shows drawer-open hotkey ack failure inside the drawer", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/ack")) {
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
    return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
  });

  renderWithQuery(
    <IncidentList items={[{ id: "inc-1", title: "HighError", status: "Triggered", severity: "P1", version: 1 }]} />,
  );
  await user.click(screen.getByRole("button", { name: "HighError" }));
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(drawer).findByText("HighError")).toBeInTheDocument();

  await user.keyboard("a");
  expect(await within(drawer).findByText("处理失败")).toBeInTheDocument();
  expect(within(drawer).getByText("请刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
});
