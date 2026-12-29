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
  expect(await screen.findByText("还没有 Monitor")).toBeInTheDocument();
});
