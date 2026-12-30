import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { CommandPalette } from "./command-palette";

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

function renderPalette() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <CommandPalette />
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

async function openPalette() {
  await userEvent.keyboard("{Meta>}k{/Meta}");
  expect(await screen.findByPlaceholderText("搜索故障或跳转页面")).toBeInTheDocument();
}

test("finds incidents by severity even when title and id do not contain the query", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (!url.includes("/api/v1/incidents")) return jsonResponse(404, { error: "not_found" });
    const parsed = new URL(url, "http://localhost");
    const status = parsed.searchParams.get("status");
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page: 1, page_size: 20, total: 0 });
    }
    return jsonResponse(200, {
      items: [
        {
          id: "inc-9",
          title: "DiskFull",
          alert_name: "VolumeUsage",
          status: "Triggered",
          severity: "P1",
        },
      ],
      page: 1,
      page_size: 100,
      total: 1,
    });
  });

  renderPalette();
  await openPalette();
  await userEvent.type(screen.getByPlaceholderText("搜索故障或跳转页面"), "P1");
  expect(await screen.findByText("DiskFull")).toBeInTheDocument();
});

test("finds incidents by alert name and status", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (!url.includes("/api/v1/incidents")) return jsonResponse(404, { error: "not_found" });
    return jsonResponse(200, {
      items: [
        {
          id: "inc-9",
          title: "DiskFull",
          alert_name: "VolumeUsage",
          status: "Acknowledged",
          severity: "P2",
        },
      ],
      page: 1,
      page_size: 100,
      total: 1,
    });
  });

  renderPalette();
  await openPalette();
  const input = screen.getByPlaceholderText("搜索故障或跳转页面");
  await userEvent.type(input, "VolumeUsage");
  expect(await screen.findByText("DiskFull")).toBeInTheDocument();

  await userEvent.clear(input);
  await userEvent.type(input, "Acknowledged");
  expect(await screen.findByText("DiskFull")).toBeInTheDocument();
});

test("finds an open incident beyond a 100-row unfiltered window", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (!url.includes("/api/v1/incidents")) return jsonResponse(404, { error: "not_found" });
    const parsed = new URL(url, "http://localhost");
    const status = parsed.searchParams.get("status");
    const page = Number(parsed.searchParams.get("page") ?? "1");
    const pageSize = Number(parsed.searchParams.get("page_size") ?? "20");
    if (!status) {
      return jsonResponse(200, {
        items: Array.from({ length: pageSize }, (_, index) => ({
          id: `resolved-${index}`,
          title: `Resolved ${index}`,
          status: "Resolved",
          severity: "P3",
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
            id: "inc-hidden",
            title: "HiddenUnacked",
            alert_name: "HiddenAlert",
            status: "Triggered",
            severity: "P1",
          },
        ],
        page,
        page_size: pageSize,
        total: 1,
      });
    }
    return jsonResponse(200, { items: [], page, page_size: pageSize, total: 0 });
  });

  renderPalette();
  await openPalette();
  await userEvent.type(screen.getByPlaceholderText("搜索故障或跳转页面"), "HiddenUnacked");
  expect(await screen.findByText("HiddenUnacked")).toBeInTheDocument();
});

test("shows search in progress before open incidents finish loading", async () => {
  let releaseIncidents: () => void = () => {};
  const incidentsGate = new Promise<void>((resolve) => {
    releaseIncidents = resolve;
  });
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (!url.includes("/api/v1/incidents")) return jsonResponse(404, { error: "not_found" });
    await incidentsGate;
    const parsed = new URL(url, "http://localhost");
    const status = parsed.searchParams.get("status");
    if (status && status !== "Triggered") {
      return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
    }
    return jsonResponse(200, {
      items: [
        {
          id: "inc-9",
          title: "DiskFull",
          alert_name: "VolumeUsage",
          status: "Triggered",
          severity: "P1",
        },
      ],
      page: 1,
      page_size: 100,
      total: 1,
    });
  });

  renderPalette();
  await openPalette();
  await userEvent.type(screen.getByPlaceholderText("搜索故障或跳转页面"), "DiskFull");
  expect(await screen.findByText("正在搜索故障")).toBeInTheDocument();
  expect(screen.queryByText("没有匹配结果。请更换关键词，或从左侧导航进入对应页面。")).not.toBeInTheDocument();

  releaseIncidents();
  expect(await screen.findByText("DiskFull")).toBeInTheDocument();
  expect(screen.queryByText("正在搜索故障")).not.toBeInTheDocument();
});

test("shows empty-result copy only after a successful search with no matches", async () => {
  let releaseIncidents: () => void = () => {};
  const incidentsGate = new Promise<void>((resolve) => {
    releaseIncidents = resolve;
  });
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (!url.includes("/api/v1/incidents")) return jsonResponse(404, { error: "not_found" });
    await incidentsGate;
    return jsonResponse(200, { items: [], page: 1, page_size: 100, total: 0 });
  });

  renderPalette();
  await openPalette();
  await userEvent.type(screen.getByPlaceholderText("搜索故障或跳转页面"), "NoSuchIncident");
  expect(await screen.findByText("正在搜索故障")).toBeInTheDocument();
  expect(screen.queryByText("没有匹配结果。请更换关键词，或从左侧导航进入对应页面。")).not.toBeInTheDocument();

  releaseIncidents();
  expect(await screen.findByText("没有匹配结果。请更换关键词，或从左侧导航进入对应页面。")).toBeInTheDocument();
  expect(screen.queryByText("正在搜索故障")).not.toBeInTheDocument();
});


