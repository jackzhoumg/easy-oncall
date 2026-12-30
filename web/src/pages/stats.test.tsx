import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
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

test("stats page loads the default seven day window", async () => {
  fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
    const url = requestUrl(input);
    if (url.includes("/api/v1/stats/overview")) {
      return jsonResponse(200, {
        alert_count: 10,
        incident_count: 4,
        noise_reduction: 0.6,
        mtta_seconds: 90,
        mttr_seconds: 600,
        ack_rate: 0.5,
        escalate_rate: 0.25,
        auto_resolve_rate: 0.1,
        top_fingerprints: [{ fingerprint: "fp-noisy", count: 7 }],
        user_stats: [{ user_id: "user-alice", ack_count: 3, avg_handle_seconds: 120 }],
      });
    }
    if (url.includes("/api/v1/reports/weekly")) {
      return jsonResponse(200, { items: [], page: 1, page_size: 4, total: 0 });
    }
    if (url.includes("/api/v1/services") || url.includes("/api/v1/users")) {
      return jsonResponse(200, {
        items: url.includes("/users")
          ? [{ id: "user-alice", username: "alice", role: "member", display_name: "Alice" }]
          : [{ id: "svc-1", name: "checkout" }],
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

  expect(await screen.findByText("原始告警数")).toBeInTheDocument();
  expect(screen.getByText("告警收敛")).toBeInTheDocument();
  expect(screen.getByText("10")).toBeInTheDocument();
  expect(screen.getByText("fp-noisy")).toBeInTheDocument();
  expect(screen.getByText("Alice")).toBeInTheDocument();
  const statsCall = fetchMock.mock.calls.find((call) => requestUrl(call[0] as RequestInfo).includes("/api/v1/stats/overview"));
  expect(statsCall).toBeTruthy();
  const url = requestUrl(statsCall?.[0] as RequestInfo);
  expect(url).toContain("from=");
  expect(url).toContain("to=");
});
