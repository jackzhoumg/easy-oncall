import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { UsersPanel } from "@/features/settings/users";

const fetchMock = vi.fn();

const boundUser = {
  id: "user-member",
  username: "member",
  role: "member",
  display_name: "Member",
  wecom_userid: "zhangsan",
  feishu_open_id: "ou_abc",
  phone: "13800000000",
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

function listResponse(items: unknown[]) {
  return jsonResponse(200, { items, page: 1, page_size: 100, total: items.length });
}

function renderUsers() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <UsersPanel />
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

test("clearing an existing user binding does not report success", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users/") && init?.method === "PUT") {
      return jsonResponse(200, boundUser);
    }
    if (url.includes("/api/v1/users")) {
      return listResponse([boundUser]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderUsers();
  expect(await screen.findByText(/企微 zhangsan/)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "编辑绑定" }));
  await user.clear(screen.getByLabelText("企业微信 userid"));
  await user.click(screen.getByRole("button", { name: "保存绑定" }));

  expect(await screen.findByText(/暂不支持解绑/)).toBeInTheDocument();
  expect(screen.getByText(/企微 zhangsan/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "保存绑定" })).toBeInTheDocument();
  expect(fetchMock.mock.calls.some((call) => {
    const init = call[1] as RequestInit | undefined;
    return init?.method === "PUT";
  })).toBe(false);
});

test("canceling user-binding edit resets the create form", async () => {
  const user = userEvent.setup();
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/users") && init?.method === "POST") {
      return jsonResponse(201, { ...boundUser, id: "user-new", username: "newbie" });
    }
    if (url.includes("/api/v1/users")) {
      return listResponse([boundUser]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  renderUsers();
  expect(await screen.findByText(/企微 zhangsan/)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "编辑绑定" }));
  expect(screen.getByLabelText("显示名")).toHaveValue("Member");
  expect(screen.getByLabelText("企业微信 userid")).toHaveValue("zhangsan");
  await user.click(screen.getByRole("button", { name: "取消编辑" }));

  expect(screen.getByLabelText("用户名")).toHaveValue("");
  expect(screen.getByLabelText("显示名")).toHaveValue("");
  expect(screen.getByLabelText("企业微信 userid")).toHaveValue("");
  expect(screen.getByLabelText("飞书 open_id")).toHaveValue("");
  expect(screen.getByLabelText("手机号")).toHaveValue("");
  expect(screen.getByRole("button", { name: "创建用户" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存绑定" })).not.toBeInTheDocument();

  await user.type(screen.getByLabelText("密码"), "secret");
  await user.click(screen.getByRole("button", { name: "创建用户" }));

  expect(
    fetchMock.mock.calls.some((call) => {
      const init = call[1] as RequestInit | undefined;
      if (init?.method !== "POST") return false;
      const body = typeof init.body === "string" ? JSON.parse(init.body) : null;
      return body?.username === "member";
    }),
  ).toBe(false);
});
