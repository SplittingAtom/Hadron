import { describe, expect, it } from "vitest";
import { stages } from "@/test/telemetry-fixtures";
import {
  count,
  durationUnit,
  formatMoment,
  formatShare,
  hasSpread,
  niceTicks,
  stageName,
  timeTicks,
  timeZoneName,
} from "./telemetry";

describe("niceTicks", () => {
  it("runs from 0 past the largest value in round steps", () => {
    expect(niceTicks(3.6)).toEqual([0, 1, 2, 3, 4]);
    expect(niceTicks(53.61)).toEqual([0, 20, 40, 60]);
    expect(niceTicks(0.3)).toEqual([0, 0.1, 0.2, 0.3]);
    expect(niceTicks(550_000)).toEqual([0, 200_000, 400_000, 600_000]);
  });
  it("gives a scale to nothing", () => {
    expect(niceTicks(0)).toEqual([0, 0.5, 1]);
  });
  it("counts whole things in whole steps", () => {
    expect(niceTicks(1, 4, true)).toEqual([0, 1]);
    expect(niceTicks(3, 4, true)).toEqual([0, 1, 2, 3]);
    expect(niceTicks(12, 4, true)).toEqual([0, 5, 10, 15]);
  });
});

describe("durationUnit", () => {
  it("picks the unit a person would say", () => {
    expect(durationUnit(90).name).toBe("seconds");
    expect(durationUnit(45 * 60).name).toBe("minutes");
    expect(durationUnit(5 * 3600).name).toBe("hours");
    expect(durationUnit(6 * 86400)).toEqual({ name: "days", seconds: 86400 });
  });
});

describe("timeTicks", () => {
  // Local times, as the axis shows them.
  const at = (day: number, hour: number, minute = 0) => new Date(2026, 11, day, hour, minute).getTime();

  it("lands on the hour and names the day once", () => {
    const ticks = timeTicks(at(27, 7, 48), at(27, 17, 8), 6);
    expect(ticks.map((t) => t.label)).toEqual(["08:00", "10:00", "12:00", "14:00", "16:00"]);
    expect(ticks.map((t) => t.day)).toEqual(["Dec 27", undefined, undefined, undefined, undefined]);
  });
  it("names the day again after midnight", () => {
    const ticks = timeTicks(at(27, 20), at(28, 4), 4);
    expect(ticks.map((t) => `${t.label} ${t.day ?? ""}`.trim())).toEqual([
      "20:00 Dec 27",
      "22:00",
      "00:00 Dec 28",
      "02:00",
      "04:00",
    ]);
  });
  it("uses dates when the steps are days", () => {
    const ticks = timeTicks(at(1, 9), at(27, 9), 5);
    expect(ticks.map((t) => t.label)).toEqual(["Dec 8", "Dec 15", "Dec 22"]);
    expect(ticks.every((t) => t.day === undefined)).toBe(true);
  });
  it("has ticks for a lane a minute old and for a year", () => {
    expect(timeTicks(at(27, 9, 0), at(27, 9, 1), 6).map((t) => t.label)).toEqual(["09:00", "09:01"]);
    expect(timeTicks(at(27, 9, 0), at(27, 9, 0), 6).map((t) => t.label)).toEqual(["09:00"]);
    expect(timeTicks(new Date(2026, 0, 1).getTime(), at(27, 0), 2).length).toBeGreaterThan(1);
  });
});

describe("words and figures", () => {
  it("names a stage, also one this build does not know", () => {
    expect(stageName("pr_to_ci_pass")).toBe("Pull request to CI pass");
    expect(stageName("a_new_stage")).toBe("a new stage");
  });
  it("draws a spread only from five samples on", () => {
    const [build, ci, review] = stages({ build: [5, 60, 90], pr_to_ci_pass: [4, 60, 90] });
    expect([hasSpread(build), hasSpread(ci), hasSpread(review)]).toEqual([true, false, false]);
  });
  it("writes moments, shares and counts", () => {
    expect(formatMoment(new Date(2026, 11, 27, 7, 5).getTime())).toBe("Dec 27, 07:05");
    expect(formatShare(0.4)).toBe("40%");
    expect(count(1, "ticket")).toBe("1 ticket");
    expect(count(2, "ticket")).toBe("2 tickets");
    expect(timeZoneName()).not.toBe("");
  });
});
