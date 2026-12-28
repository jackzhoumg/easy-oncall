import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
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
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DeskPage />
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
      return jsonResponse(200, {
        items: [
          {
            id: "inc-1",
            title: "HighError",
            status: "Triggered",
            severity: "P1",
            assignee_id: "user-admin",
            created_at: "2026-12-28T01:00:00Z",
            version: 1,
          },
        ],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    return jsonResponse(404, { error: "not_found" });
  });

  renderDesk();
  expect(await screen.findByText("Alice")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "我的待办" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "即将升级" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "进行中故障" })).toBeInTheDocument();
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
      return jsonResponse(200, {
        items: [
          {
            id: "inc-1",
            title: "HighError",
            status: "Acknowledged",
            severity: "P1",
            assignee_id: assignee,
            version: assignee === "user-admin" ? 1 : 2,
            created_at: "2026-12-28T01:00:00Z",
          },
        ],
        page: 1,
        page_size: 100,
        total: 1,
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
