import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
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

const existingSilence = {
  id: "sil-1",
  matchers: { alertname: "HighError" },
  starts_at: "2026-12-28T10:00:00+08:00",
  ends_at: "2026-12-28T12:00:00+08:00",
  created_by: "user-admin",
  comment: "维护窗口",
};

test("successful silence save resets the form to the default create window", async () => {
  const user = userEvent.setup();
  let created = false;
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/silences") && init?.method === "POST") {
      created = true;
      return jsonResponse(201, existingSilence);
    }
    if (url.includes("/api/v1/silences")) {
      return listResponse(created ? [existingSilence] : []);
    }
    if (url.includes("/api/v1/services")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSilences();
  expect(await screen.findByText("还没有静默规则")).toBeInTheDocument();
  await user.type(screen.getByLabelText("匹配标签"), "alertname=HighError");
  await user.type(screen.getByLabelText("说明"), "维护窗口");
  await user.click(screen.getByRole("button", { name: "创建静默" }));

  expect(await screen.findByText("维护窗口")).toBeInTheDocument();
  expect(screen.getByLabelText("匹配标签")).toHaveValue("");
  expect(screen.getByLabelText("说明")).toHaveValue("");
  expect(screen.getByRole("button", { name: "创建静默" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存静默" })).not.toBeInTheDocument();
});

test("canceling silence edit resets the form to the default create window", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/silences")) {
      return listResponse([existingSilence]);
    }
    if (url.includes("/api/v1/services")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderSilences();
  expect(await screen.findByText("维护窗口")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "编辑" }));
  expect(screen.getByLabelText("匹配标签")).toHaveValue("alertname=HighError");
  expect(screen.getByLabelText("说明")).toHaveValue("维护窗口");
  await user.click(screen.getByRole("button", { name: "取消编辑" }));

  expect(screen.getByLabelText("匹配标签")).toHaveValue("");
  expect(screen.getByLabelText("说明")).toHaveValue("");
  expect(screen.getByRole("button", { name: "创建静默" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存静默" })).not.toBeInTheDocument();
});
