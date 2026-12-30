import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import { StatsPage } from "@/pages/stats";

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

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("stats page shows governance metrics and top alerts", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/stats/overview")) {
      return jsonResponse(200, {
        alert_count: 10,
        incident_count: 4,
        noise_reduction: 0.6,
        mtta_seconds: 18,
        mttr_seconds: 360,
        ack_rate: 0.5,
        escalate_rate: 0.75,
        auto_resolve_rate: 0.714,
        noise_ratio: 0.714,
        noise_ratio_delta: -0.12,
        off_hours_pages: 9,
        human_mtta_seconds: 18,
        human_mttr_seconds: 360,
        top_fingerprints: [{ fingerprint: "fp-noisy", count: 7 }],
        top_alerts: [
          {
            fingerprint: "fadb3e91aa",
            title: "Redis Connection Timeout",
            service_id: "svc-1",
            service_name: "payment-service",
            count: 7,
            share: 0.7,
            auto_resolve_rate: 0.95,
            avg_resolve_seconds: 20,
            flapping: true,
            sample_incident_id: "inc-1",
          },
        ],
        hourly: Array.from({ length: 24 }, (_, hour) => ({ hour, count: hour === 3 ? 8 : 1 })),
        trend_grain: "day",
        trend: [
          { bucket: "2026-12-28", alert_count: 3, human_incident_count: 1 },
          { bucket: "2026-12-29", alert_count: 7, human_incident_count: 2 },
        ],
        prev_trend: [
          { bucket: "2026-12-26", alert_count: 5, human_incident_count: 2 },
          { bucket: "2026-12-27", alert_count: 4, human_incident_count: 1 },
        ],
        alert_deltas: [
          {
            fingerprint: "fadb3e91aa",
            title: "Redis Connection Timeout",
            service_id: "svc-1",
            service_name: "payment-service",
            current_count: 7,
            previous_count: 2,
            delta: 5,
          },
        ],
        user_stats: [
          {
            user_id: "u-1",
            display_name: "Alice",
            ack_count: 4,
            resolve_count: 3,
            avg_handle_seconds: 180,
            off_hours_ack_count: 2,
          },
        ],
      });
    }
    if (url.includes("/api/v1/me")) {
      return jsonResponse(200, { id: "admin", username: "admin", display_name: "Admin", role: "admin" });
    }
    if (url.includes("/api/v1/services")) {
      return jsonResponse(200, {
        items: [{ id: "svc-1", name: "payment-service" }],
        page: 1,
        page_size: 100,
        total: 1,
      });
    }
    return jsonResponse(401, { error: "unauthorized" });
  });

  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <StatsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );

  expect(await screen.findByText("运营分析")).toBeInTheDocument();
  expect(await screen.findByText("噪音占比")).toBeInTheDocument();
  expect(screen.getByText("71.4%")).toBeInTheDocument();
  expect(screen.getAllByText("Redis Connection Timeout").length).toBeGreaterThan(0);
  expect(screen.getByText("高频抖动")).toBeInTheDocument();
  expect(screen.getByText("告警趋势")).toBeInTheDocument();
  expect(screen.getByText("告警变化")).toBeInTheDocument();
  expect(screen.getByText("值班负载")).toBeInTheDocument();
  expect(screen.getByText("Alice")).toBeInTheDocument();
  expect(screen.getByText("+5")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "导出周报" })).toBeInTheDocument();
  expect(screen.queryByText("原始告警数")).not.toBeInTheDocument();
  expect(screen.queryByText("fp-noisy")).not.toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: "导出周报" }));
  expect(await screen.findByText(/EasyOncall 运营周报/)).toBeInTheDocument();

  const statsCall = fetchMock.mock.calls.find((call) => requestUrl(call[0] as RequestInfo).includes("/api/v1/stats/overview"));
  expect(statsCall).toBeTruthy();
  const url = requestUrl(statsCall?.[0] as RequestInfo);
  expect(url).toContain("from=");
  expect(url).toContain("to=");
});
