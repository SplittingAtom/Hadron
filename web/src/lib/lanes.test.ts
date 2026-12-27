import { describe, expect, it } from "vitest";
import { gate, lane, laneDetail, minutesAgo, run, wave, waveTicket } from "@/test/lane-fixtures";
import type { Decision, WaveTicketEvent } from "@/lib/types";
import {
  ago,
  currentGate,
  decisionIsFromEarlierRound,
  exact,
  formatDuration,
  gateStatusLabel,
  isOpenLane,
  laneDecisions,
  laneProgress,
  logActor,
  milestoneIsSetback,
  milestoneLabel,
  runsOfLane,
  secondsSince,
  sortLanes,
  waveProgress,
  words,
} from "./lanes";

const event = (type: string, data?: Record<string, unknown>): WaveTicketEvent => ({
  type: type as WaveTicketEvent["type"],
  occurred_at: minutesAgo(1),
  data,
});

describe("lane helpers", () => {
  it("writes a length of time in two units at most", () => {
    expect(formatDuration(-5)).toBe("0 s");
    expect(formatDuration(45.9)).toBe("45 s");
    expect(formatDuration(12 * 60 + 30)).toBe("12 min");
    expect(formatDuration(3 * 3600)).toBe("3 h");
    expect(formatDuration(3 * 3600 + 5 * 60)).toBe("3 h 5 min");
    expect(formatDuration(2 * 86400)).toBe("2 d");
    expect(formatDuration(2 * 86400 + 4 * 3600 + 59)).toBe("2 d 4 h");
  });

  it("says how long ago a moment was, and nothing for no moment", () => {
    const now = Date.parse("2026-12-27T12:00:00Z");
    expect(ago("2026-12-27T11:48:00Z", now)).toBe("12 min ago");
    expect(ago(undefined, now)).toBe("");
    expect(ago("not a date", now)).toBe("");
    // A clock a little ahead of the server's does not give a negative age.
    expect(secondsSince("2026-12-27T12:00:05Z", now)).toBe(0);
    expect(exact(undefined)).toBe("");
    expect(exact("2026-12-27T11:48:00Z")).not.toBe("");
  });

  it("lists active lanes first, then at a gate, planned and finished, newest first within each", () => {
    const sorted = sortLanes([
      lane({ id: "a", number: 1, status: "closed" }),
      lane({ id: "b", number: 2, status: "planned" }),
      lane({ id: "c", number: 3, status: "active" }),
      lane({ id: "d", number: 4, status: "at_gate" }),
      lane({ id: "e", number: 5, status: "active" }),
      lane({ id: "f", number: 6, status: "abandoned" }),
    ]);
    expect(sorted.map((l) => l.id)).toEqual(["e", "c", "d", "b", "a", "f"]);
    expect(isOpenLane("at_gate")).toBe(true);
    expect(isOpenLane("abandoned")).toBe(false);
  });

  it("counts progress without the cancelled tickets and without a cancelled wave", () => {
    const detail = laneDetail();
    expect(laneProgress(detail)).toEqual({ tickets: 6, done: 2, cancelled: 1, percent: 40 });
    expect(waveProgress(detail.waves![1])).toEqual({ tickets: 3, done: 0, cancelled: 1, percent: 0 });
    expect(waveProgress(wave(9, { tickets: null }))).toEqual({ tickets: 0, done: 0, cancelled: 0, percent: 0 });
    const withCancelledWave = laneDetail({
      waves: [
        wave(1, { tickets: [waveTicket(1, { status: "done" })] }),
        wave(2, { status: "cancelled", tickets: [waveTicket(2)] }),
      ],
    });
    expect(laneProgress(withCancelledWave)).toEqual({ tickets: 1, done: 1, cancelled: 0, percent: 100 });
    expect(laneProgress(laneDetail({ waves: null }))).toEqual({ tickets: 0, done: 0, cancelled: 0, percent: 0 });
  });

  it("picks the gate that is not approved yet, or else the last one", () => {
    expect(currentGate(laneDetail({ gates: null }))).toBeUndefined();
    const approved = gate({ id: "g1", status: "approved" });
    const open = gate({ id: "g2", seq: 2, status: "open" });
    expect(currentGate(laneDetail({ gates: [approved, open] }))?.id).toBe("g2");
    expect(currentGate(laneDetail({ gates: [approved] }))?.id).toBe("g1");
    expect(gateStatusLabel("submitted")).toBe("awaiting owner");
    expect(gateStatusLabel("later_status" as never)).toBe("later status");
  });

  it("knows a decision made before the latest submission", () => {
    const resubmitted = gate({ status: "submitted", submitted_at: minutesAgo(5), decided_at: minutesAgo(30) });
    expect(decisionIsFromEarlierRound(resubmitted)).toBe(true);
    expect(decisionIsFromEarlierRound(gate({ status: "rejected", submitted_at: minutesAgo(30), decided_at: minutesAgo(5) }))).toBe(false);
    expect(decisionIsFromEarlierRound(gate({ status: "submitted", submitted_at: minutesAgo(5) }))).toBe(false);
  });

  it("selects the decisions about a lane or its tickets, and the runs of a lane", () => {
    const d = (over: Partial<Decision>): Decision => ({
      id: "d",
      project_id: "p",
      key: "K-1",
      question: "?",
      options: null,
      status: "open",
      asked_by: "a",
      created_at: minutesAgo(1),
      updated_at: minutesAgo(1),
      ...over,
    });
    const about = laneDecisions(laneDetail(), [
      d({ id: "lane", lane_id: "lane-2" }),
      d({ id: "ticket", ticket_id: "t3" }),
      d({ id: "other-lane", lane_id: "lane-9" }),
      d({ id: "other-ticket", ticket_id: "t99" }),
      d({ id: "spec", spec_id: "s1" }),
    ]);
    expect(about.map((x) => x.id)).toEqual(["lane", "ticket"]);
    expect(runsOfLane([run(1), run(2, { lane_id: "lane-9" }), run(3, { lane_id: undefined })], "lane-2")).toHaveLength(1);
  });

  it("names a milestone in a few words", () => {
    expect(milestoneLabel(event("pr_opened", { pr_number: 41 }))).toBe("PR #41 opened");
    expect(milestoneLabel(event("pr_opened"))).toBe("PR opened");
    expect(milestoneLabel(event("ci", { result: "pass" }))).toBe("CI passed");
    expect(milestoneLabel(event("ci", { result: "fail", attempt: 2 }))).toBe("CI failed (attempt 2)");
    expect(milestoneLabel(event("ci", { result: "cancelled" }))).toBe("CI cancelled");
    expect(milestoneLabel(event("ci", {}))).toBe("CI ran");
    expect(milestoneLabel(event("review", { verdict: "changes_requested" }))).toBe("review: changes requested");
    expect(milestoneLabel(event("review", {}))).toBe("review: recorded");
    expect(milestoneLabel(event("fix_round", { round: 2 }))).toBe("fix round 2");
    expect(milestoneLabel(event("fix_round"))).toBe("fix round");
    expect(milestoneLabel(event("merge_queued", { pr_number: 41 }))).toBe("queued to merge #41");
    expect(milestoneLabel(event("merge_dropped", { reason: "conflict" }))).toBe("dropped from the merge queue (conflict)");
    expect(milestoneLabel(event("merge_dropped", { reason: { nested: true } }))).toBe("dropped from the merge queue");
    expect(milestoneLabel(event("merged", { pr_number: 41 }))).toBe("merged #41");
    expect(milestoneLabel(event("deployed", { environment: "staging" }))).toBe("deployed to staging");
    expect(milestoneLabel(event("deployed"))).toBe("deployed");
    expect(milestoneLabel(event("some_new_type"))).toBe("some new type");
  });

  it("marks the milestones that send a ticket back", () => {
    expect(milestoneIsSetback(event("ci", { result: "fail" }))).toBe(true);
    expect(milestoneIsSetback(event("ci", { result: "pass" }))).toBe(false);
    expect(milestoneIsSetback(event("review", { verdict: "rejected" }))).toBe(true);
    expect(milestoneIsSetback(event("review", { verdict: "approved" }))).toBe(false);
    expect(milestoneIsSetback(event("merge_dropped", { reason: "flaky" }))).toBe(true);
    expect(milestoneIsSetback(event("merged"))).toBe(false);
  });

  it("reads who wrote a log entry, when it says", () => {
    expect(logActor({ actor: "claude-a" })).toBe("claude-a");
    expect(logActor({ actor: 7 })).toBe("");
    expect(logActor(null)).toBe("");
    expect(words("cap_exceeded")).toBe("cap exceeded");
  });
});
