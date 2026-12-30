import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { SchedulesPage } from "@/pages/schedules";
import { addShanghaiDays, shanghaiDate, toShanghaiInput } from "@/lib/time";

const fetchMock = vi.fn();

const adminUser = {
  id: "user-admin",
  username: "admin",
  role: "admin",
  display_name: "Admin",
};

const memberUser = {
  id: "user-member",
  username: "member",
  role: "member",
  display_name: "Member",
};

const schedule = {
  id: "sched-1",
  name: "primary",
  rotation: "daily",
  participants: ["user-admin", "user-member"],
  starts_at: "2026-12-01T00:00:00+08:00",
};

const scheduleB = {
  id: "sched-2",
  name: "secondary",
  rotation: "weekly",
  participants: ["user-member"],
  starts_at: "2026-12-15T00:00:00+08:00",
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

function renderSchedules() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <SchedulesPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

function mockScheduleApis(options?: {
  schedules?: unknown[];
  overrides?: unknown[];
  overridesFail?: boolean;
  teams?: unknown[];
  onScheduleWrite?: (input: RequestInfo | URL, init?: RequestInit) => Response;
  onOverrideWrite?: (input: RequestInfo | URL, init?: RequestInit) => Response;
}) {
  fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/me")) {
      return jsonResponse(200, adminUser);
    }
    if (url.includes("/overrides") && init?.method && init.method !== "GET") {
      return options?.onOverrideWrite?.(input, init) ?? jsonResponse(200, {});
    }
    if (url.includes("/layers")) {
      return jsonResponse(200, { items: [] });
    }
    if (url.includes("/overrides")) {
      if (options?.overridesFail) {
        return jsonResponse(500, { error: "load_failed" });
      }
      return jsonResponse(200, options?.overrides ?? []);
    }
    if (url.includes("/oncall")) {
      return jsonResponse(200, {
        user_id: "user-admin",
        next_user_id: "user-member",
        handoff_at: "2026-12-29T00:00:00+08:00",
        override: false,
      });
    }
    if (url.includes("/api/v1/schedules") && init?.method && init.method !== "GET") {
      return options?.onScheduleWrite?.(input, init) ?? jsonResponse(200, {});
    }
    if (url.includes("/api/v1/schedules")) {
      return listResponse(options?.schedules ?? [schedule]);
    }
    if (url.includes("/api/v1/users")) {
      return listResponse([adminUser, memberUser]);
    }
    if (url.includes("/api/v1/teams")) {
      return listResponse(options?.teams ?? []);
    }
    if (url.includes("/api/v1/escalation-policies") || url.includes("/api/v1/channels")) {
      return listResponse([]);
    }
    return jsonResponse(401, { error: "unauthorized" });
  });
}

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-28T12:00:00+08:00"));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("opening an existing multi-day override keeps the original start and end", async () => {
  const user = userEvent.setup();
  const today = shanghaiDate();
  const laterDay = addShanghaiDays(today, 1);
  const endsDay = addShanghaiDays(today, 2);
  const startsAt = `${today}T08:00:00+08:00`;
  const endsAt = `${endsDay}T18:00:00+08:00`;
  mockScheduleApis({
    overrides: [
      {
        id: "ov-multi",
        schedule_id: schedule.id,
        user_id: memberUser.id,
        starts_at: startsAt,
        ends_at: endsAt,
      },
    ],
  });

  renderSchedules();
  expect(await screen.findByRole("heading", { name: "排班" })).toBeInTheDocument();
  expect(await screen.findByRole("button", { name: "primary" })).toBeInTheDocument();
  const laterSection = (await screen.findByRole("heading", { name: laterDay })).closest("section");
  expect(laterSection).toBeTruthy();
  await user.click(within(laterSection as HTMLElement).getByRole("button", { name: /Member/ }));

  expect(await screen.findByRole("heading", { name: "修改临时覆盖" })).toBeInTheDocument();
  expect(screen.getByLabelText("开始")).toHaveValue(toShanghaiInput(startsAt));
  expect(screen.getByLabelText("结束")).toHaveValue(toShanghaiInput(endsAt));
});

test("clicking an overlapping override opens the later in-effect record", async () => {
  const user = userEvent.setup();
  const today = shanghaiDate();
  const earlierStart = `${today}T08:00:00+08:00`;
  const earlierEnd = `${today}T16:00:00+08:00`;
  const laterStart = `${today}T10:00:00+08:00`;
  const laterEnd = `${today}T18:00:00+08:00`;
  mockScheduleApis({
    overrides: [
      {
        id: "ov-earlier",
        schedule_id: schedule.id,
        user_id: adminUser.id,
        starts_at: earlierStart,
        ends_at: earlierEnd,
      },
      {
        id: "ov-later",
        schedule_id: schedule.id,
        user_id: memberUser.id,
        starts_at: laterStart,
        ends_at: laterEnd,
      },
    ],
  });

  renderSchedules();
  expect(await screen.findByRole("heading", { name: today })).toBeInTheDocument();
  const todaySection = (await screen.findByRole("heading", { name: today })).closest("section");
  expect(todaySection).toBeTruthy();
  const laterSlot = within(todaySection as HTMLElement).getByRole("button", { name: /Member.*临时覆盖/ });
  await user.click(laterSlot);

  expect(await screen.findByRole("heading", { name: "修改临时覆盖" })).toBeInTheDocument();
  expect(screen.getByLabelText("开始")).toHaveValue(toShanghaiInput(laterStart));
  expect(screen.getByLabelText("结束")).toHaveValue(toShanghaiInput(laterEnd));
  expect(screen.getByLabelText("替班人")).toHaveValue(memberUser.id);
});

test("ended earlier overlap does not mark the still-active later override read-only", async () => {
  const user = userEvent.setup();
  const today = shanghaiDate();
  mockScheduleApis({
    overrides: [
      {
        id: "ov-ended-earlier",
        schedule_id: schedule.id,
        user_id: adminUser.id,
        starts_at: `${today}T00:00:00+08:00`,
        ends_at: `${today}T10:00:00+08:00`,
      },
      {
        id: "ov-active-later",
        schedule_id: schedule.id,
        user_id: memberUser.id,
        starts_at: `${today}T08:00:00+08:00`,
        ends_at: `${today}T18:00:00+08:00`,
      },
    ],
  });

  renderSchedules();
  expect(await screen.findByRole("heading", { name: today })).toBeInTheDocument();
  const todaySection = (await screen.findByRole("heading", { name: today })).closest("section");
  expect(todaySection).toBeTruthy();
  const overlapSlot = within(todaySection as HTMLElement).getByRole("button", { name: /Member.*临时覆盖/ });
  expect(within(overlapSlot).queryByText("已结束，只读")).not.toBeInTheDocument();
  await user.click(overlapSlot);

  expect(await screen.findByRole("heading", { name: "修改临时覆盖" })).toBeInTheDocument();
  expect(screen.getByLabelText("开始")).toHaveValue(toShanghaiInput(`${today}T08:00:00+08:00`));
  expect(screen.getByLabelText("结束")).toHaveValue(toShanghaiInput(`${today}T18:00:00+08:00`));
  expect(screen.queryByText("历史覆盖只读")).not.toBeInTheDocument();
});

test("ended override is not editable from the timeline", async () => {
  const user = userEvent.setup();
  const today = shanghaiDate();
  mockScheduleApis({
    overrides: [
      {
        id: "ov-ended",
        schedule_id: schedule.id,
        user_id: memberUser.id,
        starts_at: `${today}T00:00:00+08:00`,
        ends_at: `${today}T10:00:00+08:00`,
      },
    ],
  });

  renderSchedules();
  expect((await screen.findAllByText(/已结束，只读/)).length).toBeGreaterThan(0);
  const todaySection = (await screen.findByRole("heading", { name: today })).closest("section");
  expect(todaySection).toBeTruthy();
  const endedSlot = within(todaySection as HTMLElement).getByText("已结束，只读").closest("div");
  expect(endedSlot).toBeTruthy();
  expect(within(endedSlot as HTMLElement).queryByRole("button")).not.toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "修改临时覆盖" })).not.toBeInTheDocument();
  await user.click(within(todaySection as HTMLElement).getByText("已结束，只读"));
  expect(screen.queryByRole("heading", { name: "修改临时覆盖" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存覆盖" })).not.toBeInTheDocument();
});

test("month view renders the current month calendar", async () => {
  const user = userEvent.setup();
  mockScheduleApis();

  renderSchedules();
  expect(await screen.findByRole("button", { name: "primary" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "周视图" })).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "月视图" }));

  expect(await screen.findByRole("heading", { name: "2026年12月" })).toBeInTheDocument();
  expect(screen.getByText("一")).toBeInTheDocument();
  expect(screen.getByText("日")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "2026-12-01" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "2026-12-31" })).toBeInTheDocument();
});

test("override list failure still shows current on-call and the rotation timeline", async () => {
  const today = shanghaiDate();
  mockScheduleApis({ overridesFail: true });

  renderSchedules();
  expect(await screen.findByText("覆盖列表加载失败")).toBeInTheDocument();
  const oncallCard = screen.getByText("当前值班人").closest("div");
  expect(oncallCard).toBeTruthy();
  expect(within(oncallCard as HTMLElement).getByText("Admin")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: today })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: addShanghaiDays(today, 6) })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: addShanghaiDays(today, 13) })).not.toBeInTheDocument();
  await userEvent.setup().click(screen.getByRole("button", { name: "近 14 天" }));
  expect(screen.getByRole("heading", { name: addShanghaiDays(today, 13) })).toBeInTheDocument();
  expect(screen.queryByText("还没有覆盖")).not.toBeInTheDocument();
});

test("switching schedules while editing does not write the previous form onto the newly selected schedule", async () => {
  const user = userEvent.setup();
  const scheduleWrites: { url: string; method: string; body: unknown }[] = [];
  mockScheduleApis({
    schedules: [schedule, scheduleB],
    onScheduleWrite: (input, init) => {
      scheduleWrites.push({
        url: requestUrl(input),
        method: init?.method ?? "GET",
        body: init?.body ? JSON.parse(String(init.body)) : null,
      });
      return jsonResponse(200, scheduleB);
    },
  });

  renderSchedules();
  expect(await screen.findByRole("button", { name: "primary" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "secondary" })).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "编辑当前排班" }));
  const editForm = screen.getByRole("heading", { name: "编辑排班" }).closest("form");
  expect(editForm).toBeTruthy();
  const nameInput = within(editForm as HTMLElement).getByLabelText("名称");
  expect(nameInput).toHaveValue("primary");

  await user.clear(nameInput);
  await user.type(nameInput, "primary-edited");
  await user.click(screen.getByRole("button", { name: "secondary" }));

  const saveButton = screen.queryByRole("button", { name: "保存排班" });
  if (saveButton) {
    await user.click(saveButton);
  }

  const wroteScheduleB = scheduleWrites.some(
    (write) =>
      write.method === "PUT" &&
      write.url.includes(`/api/v1/schedules/${scheduleB.id}`) &&
      typeof write.body === "object" &&
      write.body !== null &&
      "name" in write.body &&
      (write.body as { name: string }).name === "primary-edited",
  );
  expect(wroteScheduleB).toBe(false);
  expect(scheduleWrites.filter((write) => write.method === "PUT" && write.url.includes(`/api/v1/schedules/${scheduleB.id}`))).toEqual(
    [],
  );
});

test("switching schedules closes an open override draft so it cannot be saved against the new schedule", async () => {
  const user = userEvent.setup();
  const today = shanghaiDate();
  const overrideWrites: { url: string; method: string }[] = [];
  mockScheduleApis({
    schedules: [schedule, scheduleB],
    overrides: [
      {
        id: "ov-a",
        schedule_id: schedule.id,
        user_id: memberUser.id,
        starts_at: `${today}T08:00:00+08:00`,
        ends_at: `${today}T18:00:00+08:00`,
      },
    ],
    onOverrideWrite: (input, init) => {
      overrideWrites.push({ url: requestUrl(input), method: init?.method ?? "GET" });
      return jsonResponse(200, {});
    },
  });

  renderSchedules();
  expect(await screen.findByRole("button", { name: "primary" })).toBeInTheDocument();
  await user.click(await screen.findByRole("button", { name: "修改" }));
  expect(await screen.findByRole("heading", { name: "修改临时覆盖" })).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "secondary" }));

  expect(screen.queryByRole("heading", { name: "修改临时覆盖" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存覆盖" })).not.toBeInTheDocument();
  const saveOverride = screen.queryByRole("button", { name: "保存覆盖" });
  if (saveOverride) {
    await user.click(saveOverride);
  }
  expect(overrideWrites.filter((write) => write.url.includes(`/api/v1/schedules/${scheduleB.id}/overrides`))).toEqual([]);
});

test("shows next on-call person and handoff time", async () => {
  mockScheduleApis();
  renderSchedules();
  const nextCard = (await screen.findByText("下一班")).closest("div");
  expect(nextCard).toBeTruthy();
  expect(await within(nextCard as HTMLElement).findByText("Member")).toBeInTheDocument();
  const handoffCard = screen.getByText("交接时间").closest("div");
  expect(handoffCard).toBeTruthy();
  expect(within(handoffCard as HTMLElement).getByText(/2026\/12\/29/)).toBeInTheDocument();
});

test("team management is reachable and empty list explains the next step", async () => {
  mockScheduleApis({ teams: [] });

  renderSchedules();
  await userEvent.setup().click(await screen.findByRole("button", { name: "团队" }));
  expect(await screen.findByRole("heading", { name: "团队" })).toBeInTheDocument();
  expect(await screen.findByText("还没有团队")).toBeInTheDocument();
  expect(
    screen.getByText("请管理员创建团队并加入成员，升级策略才能把团队作为通知对象。"),
  ).toBeInTheDocument();
  expect(await screen.findByRole("button", { name: "创建团队" })).toBeInTheDocument();
});
