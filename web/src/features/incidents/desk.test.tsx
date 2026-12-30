import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { DeskPage } from "@/pages/desk";

const fetchMock = vi.fn();

const adminUser = {
  id: "user-admin",
  username: "admin",
  role: "admin",
  display_name: "Admin",
};

const alice = {
  id: "user-alice",
  username: "alice",
  role: "member",
  display_name: "Alice",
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

function renderDesk() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DeskPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { ...view, client };
}

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("shows current oncall and desk panels", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) return jsonResponse(200, adminUser);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [adminUser, alice], page: 1, page_size: 100, total: 2 });
    }
    if (url.includes("/oncall")) return jsonResponse(200, { user_id: "user-alice" });
    if (url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [{ id: "sch-1", name: "primary" }], page: 1, page_size: 100, total: 1 });
    }
    if (url.includes("/api/v1/incidents")) {
      const status = new URL(url, "http://localhost").searchParams.get("status");
      const incident = {
        id: "inc-1",
        title: "HighError",
        status: "Triggered",
        severity: "P1",
        assignee_id: "user-admin",
        created_at: "2026-12-28T01:00:00Z",
        version: 1,
      };
      const items = !status || status === incident.status ? [incident] : [];
      return jsonResponse(200, {
        items,
        page: 1,
        page_size: 100,
        total: items.length,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderDesk();
  expect(await screen.findByText("Alice")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "我的待办" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "即将升级" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "处理中" })).toBeInTheDocument();
  expect(screen.getAllByText("HighError").length).toBeGreaterThan(0);
});

test("drops reassigned incident from previous assignee todo after refresh", async () => {
  const user = userEvent.setup();
  let assignee = "user-admin";
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) return jsonResponse(200, adminUser);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [adminUser, alice], page: 1, page_size: 100, total: 2 });
    }
    if (url.includes("/api/v1/schedules") && !url.includes("/oncall")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    if (url.includes("/reassign") && init?.method === "POST") {
      assignee = "user-alice";
      return jsonResponse(200, { id: "inc-1", assignee_id: assignee, status: "Acknowledged", version: 2 });
    }
    if (url.includes("/api/v1/incidents/inc-1") && !url.includes("/reassign")) {
      return jsonResponse(200, {
        id: "inc-1",
        title: "HighError",
        status: "Acknowledged",
        severity: "P1",
        assignee_id: assignee,
        version: assignee === "user-admin" ? 1 : 2,
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents")) {
      const status = new URL(url, "http://localhost").searchParams.get("status");
      const incident = {
        id: "inc-1",
        title: "HighError",
        status: "Acknowledged",
        severity: "P1",
        assignee_id: assignee,
        version: assignee === "user-admin" ? 1 : 2,
        created_at: "2026-12-28T01:00:00Z",
      };
      const items = !status || status === incident.status ? [incident] : [];
      return jsonResponse(200, {
        items,
        page: 1,
        page_size: 100,
        total: items.length,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderDesk();
  expect(await screen.findByRole("heading", { name: "我的待办" })).toBeInTheDocument();
  expect(screen.getAllByText("HighError").length).toBeGreaterThan(0);

  await user.click(screen.getAllByRole("button", { name: "HighError" })[0]);
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  await user.selectOptions(await screen.findByLabelText("转交"), "user-alice");
  await user.click(screen.getByRole("button", { name: "转交" }));

  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-1/reassign", expect.anything());
  });
  await waitFor(() => {
    const todo = screen.getByRole("heading", { name: "我的待办" }).closest("section");
    expect(todo).toHaveTextContent("当前没有待办");
  });
});

function parseIncidentsQuery(url: string) {
  const parsed = new URL(url, "http://localhost");
  return {
    status: parsed.searchParams.get("status"),
    page: Number(parsed.searchParams.get("page") ?? "1"),
    pageSize: Number(parsed.searchParams.get("page_size") ?? "20"),
  };
}

function mockDeskBasics(
  handler?: (url: string, init?: RequestInit) => Response | Promise<Response | null> | null,
) {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    const override = handler ? await handler(url, init) : null;
    if (override) return override;
    if (url.includes("/api/v1/me")) return jsonResponse(200, adminUser);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [adminUser, alice], page: 1, page_size: 100, total: 2 });
    }
    if (url.includes("/oncall")) return jsonResponse(200, { user_id: "user-alice" });
    if (url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [{ id: "sch-1", name: "primary" }], page: 1, page_size: 100, total: 1 });
    }
    return jsonResponse(404, { error: "not_found" });
  });
}

test("keeps unacked incidents visible when resolved rows fill the unfiltered window", async () => {
  mockDeskBasics(async (url) => {
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (!status) {
      return jsonResponse(200, {
        items: Array.from({ length: pageSize }, (_, index) => ({
          id: `resolved-${index}`,
          title: `Resolved ${index}`,
          status: "Resolved",
          severity: "P3",
          created_at: "2026-12-28T01:00:00Z",
          version: 1,
        })),
        page,
        page_size: pageSize,
        total: pageSize + 1,
      });
    }
    if (status === "Triggered") {
      return jsonResponse(200, {
        items: [
          {
            id: "inc-unacked",
            title: "UnackedStillOpen",
            status: "Triggered",
            severity: "P1",
            created_at: "2026-12-28T01:00:00Z",
            version: 1,
          },
        ],
        page,
        page_size: pageSize,
        total: 1,
      });
    }
    return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
  });

  renderDesk();
  expect((await screen.findAllByText("UnackedStillOpen")).length).toBeGreaterThan(0);
  expect(screen.queryByText("Resolved 0")).not.toBeInTheDocument();
});

test("paginates open incidents until total is covered", async () => {
  mockDeskBasics(async (url) => {
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    const total = pageSize + 1;
    if (page === 1) {
      return jsonResponse(200, {
        items: Array.from({ length: pageSize }, (_, index) => ({
          id: `trig-${index}`,
          title: `Triggered ${index}`,
          status: "Triggered",
          severity: "P2",
          created_at: "2026-12-28T01:00:00Z",
          version: 1,
        })),
        page,
        page_size: pageSize,
        total,
      });
    }
    return jsonResponse(200, {
      items: [
        {
          id: "inc-paged",
          title: "PagedUnacked",
          status: "Triggered",
          severity: "P1",
          created_at: "2026-12-27T01:00:00Z",
          version: 1,
        },
      ],
      page,
      page_size: pageSize,
      total,
    });
  });

  renderDesk();
  expect((await screen.findAllByText("PagedUnacked")).length).toBeGreaterThan(0);
});

test("shows escalating incidents before a long todo list", async () => {
  mockDeskBasics(async (url) => {
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered" && status !== "Acknowledged") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    if (status === "Acknowledged" || !status) {
      return jsonResponse(200, {
        items: Array.from({ length: 8 }, (_, index) => ({
          id: `todo-${index}`,
          title: `Todo ${index}`,
          status: "Acknowledged",
          severity: "P2",
          assignee_id: "user-admin",
          created_at: "2026-12-28T02:00:00Z",
          version: 1,
        })),
        page,
        page_size: pageSize,
        total: 8,
      });
    }
    return jsonResponse(200, {
      items: [
        {
          id: "inc-unacked",
          title: "NeedAckNow",
          status: "Triggered",
          severity: "P1",
          created_at: "2026-12-28T01:00:00Z",
          version: 1,
        },
      ],
      page,
      page_size: pageSize,
      total: 1,
    });
  });

  renderDesk();
  const escalating = await screen.findByRole("heading", { name: "即将升级" });
  const todo = screen.getByRole("heading", { name: "我的待办" });
  expect(escalating.compareDocumentPosition(todo) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getAllByText("NeedAckNow").length).toBeGreaterThan(0);
});

test("does not treat in-flight oncall as a missing oncall person", async () => {
  let resolveOncall: (value: Response) => void = () => {};
  const oncallPromise = new Promise<Response>((resolve) => {
    resolveOncall = resolve;
  });
  mockDeskBasics(async (url) => {
    if (url.includes("/oncall")) return oncallPromise;
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(await screen.findByText("正在读取值班人")).toBeInTheDocument();
  expect(screen.queryByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。")).not.toBeInTheDocument();

  resolveOncall(jsonResponse(200, { user_id: "user-alice" }));
  expect(await screen.findByText("Alice")).toBeInTheDocument();
});

test("shows oncall load failure separately from an empty oncall result", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/oncall")) return jsonResponse(500, { error: "internal_error" });
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(await screen.findByText("值班人加载失败")).toBeInTheDocument();
  expect(screen.getByText("请检查网络后重试，或先处理下方未认领故障。")).toBeInTheDocument();
  expect(screen.queryByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。")).not.toBeInTheDocument();
});

test("shows empty oncall only after the oncall request completes", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/oncall")) return jsonResponse(400, { error: "invalid_schedule" });
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(
    await screen.findByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"),
  ).toBeInTheDocument();
  expect(screen.queryByText("值班人加载失败")).not.toBeInTheDocument();
});

test("treats uncomputable oncall as empty rather than load failure", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/oncall")) return jsonResponse(400, { error: "invalid_schedule" });
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(
    await screen.findByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"),
  ).toBeInTheDocument();
  expect(screen.getByText("当前没有值班人")).toBeInTheDocument();
  expect(screen.queryByText("值班人加载失败")).not.toBeInTheDocument();
  expect(screen.queryByText("请检查网络后重试，或先处理下方未认领故障。")).not.toBeInTheDocument();
});

test("keeps computed oncall names when another schedule cannot be computed", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/api/v1/schedules/sch-ok/oncall")) {
      return jsonResponse(200, { user_id: "user-alice" });
    }
    if (url.includes("/api/v1/schedules/sch-bad/oncall")) {
      return jsonResponse(400, { error: "invalid_schedule" });
    }
    if (url.includes("/api/v1/schedules") && !url.includes("/oncall")) {
      return jsonResponse(200, {
        items: [
          { id: "sch-ok", name: "primary" },
          { id: "sch-bad", name: "broken" },
        ],
        page: 1,
        page_size: 100,
        total: 2,
      });
    }
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(await screen.findByText("Alice")).toBeInTheDocument();
  expect(screen.queryByText("值班人加载失败")).not.toBeInTheDocument();
  expect(
    screen.queryByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"),
  ).not.toBeInTheDocument();
});

test("keeps oncall unauthorized as an error rather than empty oncall", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/oncall")) return jsonResponse(401, { error: "unauthorized" });
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(await screen.findByText("值班人加载失败")).toBeInTheDocument();
  expect(
    screen.queryByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"),
  ).not.toBeInTheDocument();
});

test("keeps oncall forbidden as an error rather than empty oncall", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/oncall")) return jsonResponse(403, { error: "forbidden" });
    if (url.includes("/api/v1/incidents")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return null;
  });

  renderDesk();
  expect(await screen.findByText("值班人加载失败")).toBeInTheDocument();
  expect(
    screen.queryByText("排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"),
  ).not.toBeInTheDocument();
});

test("shows desk action failure and retry next step", async () => {
  mockDeskBasics(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    return jsonResponse(200, {
      items: [
        {
          id: "inc-1",
          title: "HighError",
          status: "Triggered",
          severity: "P1",
          created_at: "2026-12-28T01:00:00Z",
          version: 1,
        },
      ],
      page,
      page_size: pageSize,
      total: 1,
    });
  });

  renderDesk();
  expect((await screen.findAllByText("HighError")).length).toBeGreaterThan(0);
  await userEvent.click(screen.getAllByRole("button", { name: "认领" })[0]);
  expect(await screen.findByText("处理失败")).toBeInTheDocument();
  expect(screen.getByText("请刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
});

function mockOpenUnacked(url: string) {
  if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
  const { status, page, pageSize } = parseIncidentsQuery(url);
  if (status && status !== "Triggered") {
    return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
  }
  return jsonResponse(200, {
    items: [
      {
        id: "inc-unacked",
        title: "UnackedStillOpen",
        status: "Triggered",
        severity: "P1",
        created_at: "2026-12-28T01:00:00Z",
        version: 1,
      },
    ],
    page,
    page_size: pageSize,
    total: 1,
  });
}

test("keeps unacked incidents visible when the user directory fails", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/api/v1/users")) return jsonResponse(500, { error: "internal_error" });
    return mockOpenUnacked(url);
  });

  renderDesk();
  expect((await screen.findAllByText("UnackedStillOpen")).length).toBeGreaterThan(0);
  expect(screen.getByRole("heading", { name: "即将升级" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "我的待办" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "处理中" })).toBeInTheDocument();
  expect(screen.getByText("用户列表加载失败")).toBeInTheDocument();
  expect(screen.getByText("请检查网络后重试。故障仍可处理；转交前请先刷新用户列表。")).toBeInTheDocument();
  expect(screen.queryByText("值班台加载失败")).not.toBeInTheDocument();
});

test("keeps unacked incidents visible when schedules fail", async () => {
  mockDeskBasics(async (url) => {
    if (url.includes("/api/v1/schedules") && !url.includes("/oncall")) {
      return jsonResponse(500, { error: "internal_error" });
    }
    return mockOpenUnacked(url);
  });

  renderDesk();
  expect((await screen.findAllByText("UnackedStillOpen")).length).toBeGreaterThan(0);
  expect(screen.getByRole("heading", { name: "即将升级" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "我的待办" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "处理中" })).toBeInTheDocument();
  expect(screen.getByText("排班加载失败")).toBeInTheDocument();
  expect(screen.getByText("排班加载失败。请检查网络后重试，或请管理员确认排班服务可用。")).toBeInTheDocument();
  expect(screen.queryByText("值班台加载失败")).not.toBeInTheDocument();
  expect(screen.queryByText("请管理员创建排班。创建后这里会显示当前值班人，你也可以先处理下方故障。")).not.toBeInTheDocument();
});

test("acks the first escalating incident with A even when todos exist", async () => {
  const user = userEvent.setup();
  mockDeskBasics(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, { id: "inc-unacked", status: "Acknowledged", version: 2 });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered" && status !== "Acknowledged") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    if (status === "Acknowledged" || !status) {
      return jsonResponse(200, {
        items: [
          {
            id: "todo-1",
            title: "AlreadyAckedTodo",
            status: "Acknowledged",
            severity: "P2",
            assignee_id: "user-admin",
            created_at: "2026-12-28T02:00:00Z",
            version: 1,
          },
        ],
        page,
        page_size: pageSize,
        total: 1,
      });
    }
    return jsonResponse(200, {
      items: [
        {
          id: "inc-unacked",
          title: "NeedAckNow",
          status: "Triggered",
          severity: "P1",
          created_at: "2026-12-28T01:00:00Z",
          version: 1,
        },
      ],
      page,
      page_size: pageSize,
      total: 1,
    });
  });

  renderDesk();
  expect((await screen.findAllByText("NeedAckNow")).length).toBeGreaterThan(0);
  expect(screen.getAllByText("AlreadyAckedTodo").length).toBeGreaterThan(0);

  const escalating = screen.getByRole("heading", { name: "即将升级" }).closest("section");
  const todo = screen.getByRole("heading", { name: "我的待办" }).closest("section");
  expect(escalating).not.toBeNull();
  expect(todo).not.toBeNull();
  expect(within(escalating as HTMLElement).getByRole("row", { name: /NeedAckNow/ })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  expect(within(todo as HTMLElement).getByRole("row", { name: /AlreadyAckedTodo/ })).toHaveAttribute(
    "aria-selected",
    "false",
  );

  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-unacked/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/todo-1/ack", expect.anything());
});

function deskIncident(
  id: string,
  title: string,
  extras: Record<string, unknown> = {},
) {
  return {
    id,
    title,
    status: "Triggered",
    severity: "P1",
    created_at: "2026-12-28T01:00:00Z",
    version: 1,
    ...extras,
  };
}

test("does not ack another incident after resolving the open drawer incident", async () => {
  const user = userEvent.setup();
  let drawerResolved = false;
  mockDeskBasics(async (url, init) => {
    if (url.includes("/resolve") && init?.method === "POST") {
      drawerResolved = true;
      return jsonResponse(200, { id: "inc-drawer", status: "Resolved", version: 2 });
    }
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, {
        id: url.includes("inc-drawer") ? "inc-drawer" : "inc-escalating",
        status: "Acknowledged",
        version: 2,
      });
    }
    if (url.includes("/api/v1/incidents/inc-drawer")) {
      return jsonResponse(200, {
        ...deskIncident("inc-drawer", "DrawerTarget", {
          status: drawerResolved ? "Resolved" : "Triggered",
          version: drawerResolved ? 2 : 1,
        }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents/inc-escalating")) {
      return jsonResponse(200, {
        ...deskIncident("inc-escalating", "NeedAckNow"),
        events: [],
        alerts: [],
      });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    const items = [
      deskIncident("inc-escalating", "NeedAckNow", { created_at: "2026-12-28T00:00:00Z" }),
      ...(drawerResolved ? [] : [deskIncident("inc-drawer", "DrawerTarget", { created_at: "2026-12-28T02:00:00Z" })]),
    ];
    return jsonResponse(200, { items, page, page_size: pageSize, total: items.length });
  });

  renderDesk();
  expect((await screen.findAllByText("DrawerTarget")).length).toBeGreaterThan(0);
  await user.click(screen.getAllByRole("button", { name: "DrawerTarget" })[0]);
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(drawer).findByText("DrawerTarget")).toBeInTheDocument();

  await user.click(within(drawer).getByRole("button", { name: "解决" }));
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-drawer/resolve", expect.anything());
  });
  await waitFor(() => {
    expect(screen.queryAllByRole("button", { name: "DrawerTarget" }).length).toBe(0);
  });

  await user.keyboard("a");
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-escalating/ack", expect.anything());
});

test("acks the open drawer incident with A even when it is no longer in the open list", async () => {
  const user = userEvent.setup();
  let hideDrawerIncident = false;
  mockDeskBasics(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, {
        id: url.includes("inc-drawer") ? "inc-drawer" : "inc-escalating",
        status: "Acknowledged",
        version: 2,
      });
    }
    if (url.includes("/api/v1/incidents/inc-drawer")) {
      return jsonResponse(200, {
        ...deskIncident("inc-drawer", "DrawerTarget", { version: 4 }),
        events: [],
        alerts: [],
      });
    }
    if (url.includes("/api/v1/incidents/inc-escalating")) {
      return jsonResponse(200, {
        ...deskIncident("inc-escalating", "NeedAckNow"),
        events: [],
        alerts: [],
      });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    const items = [
      deskIncident("inc-escalating", "NeedAckNow", { created_at: "2026-12-28T00:00:00Z" }),
      ...(hideDrawerIncident
        ? []
        : [deskIncident("inc-drawer", "DrawerTarget", { created_at: "2026-12-28T02:00:00Z" })]),
    ];
    return jsonResponse(200, { items, page, page_size: pageSize, total: items.length });
  });

  const { client } = renderDesk();
  expect((await screen.findAllByText("DrawerTarget")).length).toBeGreaterThan(0);
  await user.click(screen.getAllByRole("button", { name: "DrawerTarget" })[0]);
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();
  expect((await screen.findAllByText("DrawerTarget")).length).toBeGreaterThan(0);

  hideDrawerIncident = true;
  await client.invalidateQueries({ queryKey: ["incidents", "open"] });
  await waitFor(() => {
    expect(screen.queryAllByRole("button", { name: "DrawerTarget" }).length).toBe(0);
  });

  await user.keyboard("a");
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/incidents/inc-drawer/ack", expect.anything());
  });
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-escalating/ack", expect.anything());
});

test("does not ack another incident while the open drawer detail is not ready", async () => {
  const user = userEvent.setup();
  let hideDrawerIncident = false;
  let resolveDetail: (value: Response) => void = () => {};
  const detailPromise = new Promise<Response>((resolve) => {
    resolveDetail = resolve;
  });
  mockDeskBasics(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(200, {
        id: url.includes("inc-drawer") ? "inc-drawer" : "inc-escalating",
        status: "Acknowledged",
        version: 2,
      });
    }
    if (url.includes("/api/v1/incidents/inc-drawer")) {
      return detailPromise;
    }
    if (url.includes("/api/v1/incidents/inc-escalating")) {
      return jsonResponse(200, {
        ...deskIncident("inc-escalating", "NeedAckNow"),
        events: [],
        alerts: [],
      });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    const items = [
      deskIncident("inc-escalating", "NeedAckNow", { created_at: "2026-12-28T00:00:00Z" }),
      ...(hideDrawerIncident
        ? []
        : [deskIncident("inc-drawer", "DrawerTarget", { created_at: "2026-12-28T02:00:00Z" })]),
    ];
    return jsonResponse(200, { items, page, page_size: pageSize, total: items.length });
  });

  const { client } = renderDesk();
  expect((await screen.findAllByText("DrawerTarget")).length).toBeGreaterThan(0);
  await user.click(screen.getAllByRole("button", { name: "DrawerTarget" })[0]);
  expect(await screen.findByRole("dialog", { name: "故障详情" })).toBeInTheDocument();

  hideDrawerIncident = true;
  await client.invalidateQueries({ queryKey: ["incidents", "open"] });
  await waitFor(() => {
    expect(screen.queryAllByRole("button", { name: "DrawerTarget" }).length).toBe(0);
  });

  await user.keyboard("a");
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-escalating/ack", expect.anything());
  expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/incidents/inc-drawer/ack", expect.anything());

  resolveDetail(
    jsonResponse(200, {
      ...deskIncident("inc-drawer", "DrawerTarget"),
      events: [],
      alerts: [],
    }),
  );
});

test("clears desk action failure when focusing another incident", async () => {
  const user = userEvent.setup();
  mockDeskBasics(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1") || url.includes("/api/v1/incidents/inc-2")) {
      const id = url.includes("inc-2") ? "inc-2" : "inc-1";
      return jsonResponse(200, {
        ...deskIncident(id, id === "inc-2" ? "DiskFull" : "HighError"),
        events: [],
        alerts: [],
      });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    return jsonResponse(200, {
      items: [
        deskIncident("inc-1", "HighError", { created_at: "2026-12-28T00:00:00Z" }),
        deskIncident("inc-2", "DiskFull", { created_at: "2026-12-28T02:00:00Z", severity: "P2" }),
      ],
      page,
      page_size: pageSize,
      total: 2,
    });
  });

  renderDesk();
  expect((await screen.findAllByText("HighError")).length).toBeGreaterThan(0);
  await user.keyboard("a");
  expect(await screen.findByText("处理失败")).toBeInTheDocument();

  await user.click(screen.getAllByRole("row", { name: /DiskFull/ })[0]);
  await waitFor(() => {
    expect(screen.queryByText("处理失败")).not.toBeInTheDocument();
  });
});

test("shows drawer-open hotkey ack failure inside the drawer", async () => {
  const user = userEvent.setup();
  mockDeskBasics(async (url, init) => {
    if (url.includes("/ack") && init?.method === "POST") {
      return jsonResponse(500, { error: "internal_error" });
    }
    if (url.includes("/api/v1/incidents/inc-1")) {
      return jsonResponse(200, {
        ...deskIncident("inc-1", "HighError"),
        events: [],
        alerts: [],
      });
    }
    if (!url.includes("/api/v1/incidents") || url.includes("/api/v1/incidents/")) return null;
    const { status, page, pageSize } = parseIncidentsQuery(url);
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
    }
    return jsonResponse(200, {
      items: [deskIncident("inc-1", "HighError")],
      page,
      page_size: pageSize,
      total: 1,
    });
  });

  renderDesk();
  expect((await screen.findAllByText("HighError")).length).toBeGreaterThan(0);
  await user.click(screen.getAllByRole("button", { name: "HighError" })[0]);
  const drawer = await screen.findByRole("dialog", { name: "故障详情" });
  expect(await within(drawer).findByText("HighError")).toBeInTheDocument();

  await user.keyboard("a");
  expect(await within(drawer).findByText("处理失败")).toBeInTheDocument();
  expect(within(drawer).getByText("请刷新列表后重试，或打开详情确认当前状态。")).toBeInTheDocument();
});

test("refreshes the desk so a new incident appears without a manual reload", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  let showNew = false;
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) return jsonResponse(200, adminUser);
    if (url.includes("/api/v1/users")) {
      return jsonResponse(200, { items: [adminUser, alice], page: 1, page_size: 100, total: 2 });
    }
    if (url.includes("/oncall")) return jsonResponse(200, { user_id: "user-alice" });
    if (url.includes("/api/v1/schedules")) {
      return jsonResponse(200, { items: [{ id: "sch-1", name: "primary" }], page: 1, page_size: 100, total: 1 });
    }
    if (url.includes("/api/v1/incidents")) {
      const status = new URL(url, "http://localhost").searchParams.get("status");
      const items = showNew && (!status || status === "Triggered")
        ? [{ id: "inc-new", title: "FreshAlert", status: "Triggered", severity: "P1", version: 1 }]
        : [];
      return jsonResponse(200, { items, page: 1, page_size: 100, total: items.length });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderDesk();
  expect(await screen.findByText("当前没有待处理故障")).toBeInTheDocument();
  showNew = true;
  await vi.advanceTimersByTimeAsync(5000);
  expect((await screen.findAllByText("FreshAlert")).length).toBeGreaterThan(0);
  vi.useRealTimers();
});
