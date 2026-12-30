import { describe, expect, it } from "vitest";
import {
  expiryFromDateInput,
  isKeyExpired,
  keyRoleTone,
  lastPersonalExpiry,
  ownerKeyCommand,
  todayDateInput,
} from "./api-keys";

describe("ownerKeyCommand", () => {
  it("is the server-side command for the project, run through kubectl exec", () => {
    const command = ownerKeyCommand("demo");
    expect(command).toContain("kubectl -n <namespace> exec deploy/<release> -- hadron keys create");
    expect(command).toContain("--project demo --name owner --role owner");
  });
});

describe("isKeyExpired", () => {
  const now = new Date("2030-06-15T12:00:00Z");

  it("is false for a key with no expiry", () => {
    expect(isKeyExpired({}, now)).toBe(false);
  });

  it("is false before the expiry and true from it onwards", () => {
    expect(isKeyExpired({ expires_at: "2030-06-15T12:00:01Z" }, now)).toBe(false);
    expect(isKeyExpired({ expires_at: "2030-06-15T12:00:00Z" }, now)).toBe(true);
    expect(isKeyExpired({ expires_at: "2030-06-01T00:00:00Z" }, now)).toBe(true);
  });

  it("uses the current time by default", () => {
    expect(isKeyExpired({ expires_at: "2000-01-01T00:00:00Z" })).toBe(true);
  });
});

describe("expiryFromDateInput", () => {
  it("is the last second of the chosen day, local time", () => {
    const iso = expiryFromDateInput("2030-06-15");
    expect(iso).toBe(new Date(2030, 5, 15, 23, 59, 59).toISOString());
  });

  it("is undefined for an empty or unreadable value", () => {
    expect(expiryFromDateInput("")).toBeUndefined();
    expect(expiryFromDateInput("soon")).toBeUndefined();
  });
});

describe("todayDateInput", () => {
  it("formats the local date with padding", () => {
    expect(todayDateInput(new Date(2030, 0, 5, 9, 0, 0))).toBe("2030-01-05");
    expect(todayDateInput()).toMatch(/^\d{4}-\d{2}-\d{2}$/);
  });
});

describe("lastPersonalExpiry", () => {
  it("is a day whose end is within 365 days, at any time of today", () => {
    for (const now of [new Date(2030, 0, 1, 0, 0, 1), new Date(2030, 5, 15, 12), new Date(2031, 11, 31, 23, 59, 58)]) {
      const end = new Date(expiryFromDateInput(lastPersonalExpiry(now))!);
      const days = (end.getTime() - now.getTime()) / 86_400_000;
      expect(days).toBeLessThanOrEqual(365);
      expect(days).toBeGreaterThan(363);
    }
  });
});

describe("keyRoleTone", () => {
  it("gives the owner role its own tone", () => {
    expect(keyRoleTone.owner).not.toBe(keyRoleTone.agent);
  });
});
