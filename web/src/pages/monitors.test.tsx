import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, vi } from "vitest";
import { MonitorsPage } from "@/pages/monitors";

afterEach(() => {
  vi.unstubAllGlobals();
});

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <MonitorsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

test("shows empty monitor guidance", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/api/v1/me")) {
        return new Response(JSON.stringify({ id: "1", username: "admin", role: "admin", display_name: "Admin" }), { status: 200 });
      }
      return new Response(JSON.stringify({ items: [], page: 1, page_size: 100, total: 0 }), { status: 200 });
    }),
  );
  renderPage();
  expect(await screen.findByRole("heading", { name: "拨测" })).toBeInTheDocument();
  expect(await screen.findByText("还没有监控")).toBeInTheDocument();
});

test("shows monitor heartbeat and 24h uptime", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/api/v1/me")) {
        return new Response(JSON.stringify({ id: "1", username: "admin", role: "admin", display_name: "Admin" }), { status: 200 });
      }
      if (url.includes("/api/v1/monitors/") && !url.includes("?")) {
        return new Response(
          JSON.stringify({
            id: "m1",
            name: "API 健康检查",
            type: "http",
            enabled: true,
            spec: { url: "http://api:8080/healthz" },
            service_id: "s1",
            severity: "P2",
            interval_seconds: 30,
            timeout_seconds: 5,
            last_status: "up",
            last_latency_ms: 18,
            probe_ids: ["p1"],
            uptime_24h: 99.2,
            fail_threshold: 3,
            consecutive_fail: 0,
            heartbeat: [
              { ok: true, checked_at: "2026-12-30T05:00:00Z", latency_ms: 16 },
              { ok: false, checked_at: "2026-12-30T05:01:00Z", latency_ms: 0, error: "timeout" },
              { ok: true, checked_at: "2026-12-30T05:02:00Z", latency_ms: 18 },
            ],
          }),
          { status: 200 },
        );
      }
      if (url.includes("/api/v1/monitors")) {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: "m1",
                name: "API 健康检查",
                type: "http",
                enabled: true,
                spec: { url: "http://api:8080/healthz" },
                service_id: "s1",
                severity: "P2",
                interval_seconds: 30,
                timeout_seconds: 5,
                last_status: "up",
                last_latency_ms: 18,
                probe_ids: ["p1"],
                uptime_24h: 99.2,
                heartbeat: [
                  { ok: true, checked_at: "2026-12-30T05:00:00Z", latency_ms: 16 },
                  { ok: false, checked_at: "2026-12-30T05:01:00Z", latency_ms: 0, error: "timeout" },
                  { ok: true, checked_at: "2026-12-30T05:02:00Z", latency_ms: 18 },
                ],
              },
            ],
            page: 1,
            page_size: 100,
            total: 1,
          }),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify({ items: [], page: 1, page_size: 100, total: 0 }), { status: 200 });
    }),
  );
  renderPage();
  expect((await screen.findAllByText("API 健康检查")).length).toBeGreaterThan(0);
  expect((await screen.findAllByText("99.2%")).length).toBeGreaterThan(0);
  expect((await screen.findAllByLabelText("最近检查心跳条")).length).toBeGreaterThan(0);
});
