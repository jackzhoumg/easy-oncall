import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { WeekTimeline } from "./week-timeline";

test("renders current oncall on week timeline", () => {
  render(
    <WeekTimeline
      days={["2026-12-28"]}
      slots={[{ user: "alice", start: "2026-12-28T00:00:00+08:00", end: "2026-12-29T00:00:00+08:00" }]}
    />,
  );
  expect(screen.getByText("alice")).toBeInTheDocument();
});

test("clicking a timeline segment reports the selected window", async () => {
  const user = userEvent.setup();
  const onSelect = vi.fn();
  const slot = { user: "alice", start: "2026-12-28T00:00:00+08:00", end: "2026-12-29T00:00:00+08:00" };
  render(<WeekTimeline days={["2026-12-28"]} slots={[slot]} onSelect={onSelect} />);
  await user.click(screen.getByRole("button", { name: /alice/ }));
  expect(onSelect).toHaveBeenCalledWith(slot);
});

test("ended override segments are not clickable", async () => {
  const user = userEvent.setup();
  const onSelect = vi.fn();
  const slot = {
    user: "alice",
    start: "2026-12-28T00:00:00+08:00",
    end: "2026-12-28T10:00:00+08:00",
    override: true,
    ended: true,
  };
  render(<WeekTimeline days={["2026-12-28"]} slots={[slot]} onSelect={onSelect} />);
  expect(screen.getByText("alice")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /alice/ })).not.toBeInTheDocument();
  await user.click(screen.getByText("alice"));
  expect(onSelect).not.toHaveBeenCalled();
});
