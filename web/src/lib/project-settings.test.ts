import { describe, expect, it } from "vitest";
import { isNumberText, workflowForm, workflowSettings } from "./project-settings";

describe("workflowForm", () => {
  it("gives the defaults when the project has no settings", () => {
    expect(workflowForm(undefined)).toEqual({
      mergedMeansDone: false,
      coordinatorNotes: false,
      laneStale: "30",
      overdue: { implementer: "120", reviewer: "45", chore: "30", other: "60" },
    });
  });

  it("takes what is set and defaults the rest", () => {
    expect(
      workflowForm({ merged_means_done: true, coordinator_notes: true, run_overdue_minutes: { chore: 5 } }),
    ).toEqual({
      mergedMeansDone: true,
      coordinatorNotes: true,
      laneStale: "30",
      overdue: { implementer: "120", reviewer: "45", chore: "5", other: "60" },
    });
  });
});

describe("workflowSettings", () => {
  const form = workflowForm({ lane_stale_minutes: 15 });

  it("sends every setting of the form as a number", () => {
    expect(workflowSettings(form)).toEqual({
      merged_means_done: false,
      coordinator_notes: false,
      lane_stale_minutes: 15,
      run_overdue_minutes: { implementer: 120, reviewer: 45, chore: 30, other: 60 },
    });
  });

  it("sends a value the server will refuse, so that the server says why", () => {
    expect(workflowSettings({ ...form, laneStale: "0" })?.lane_stale_minutes).toBe(0);
    expect(workflowSettings({ ...form, laneStale: "1.5" })?.lane_stale_minutes).toBe(1.5);
  });

  it("sends nothing while a threshold is empty or not a number", () => {
    expect(workflowSettings({ ...form, laneStale: " " })).toBeNull();
    expect(workflowSettings({ ...form, overdue: { ...form.overdue, other: "soon" } })).toBeNull();
    expect(isNumberText("12")).toBe(true);
    expect(isNumberText("")).toBe(false);
  });
});
