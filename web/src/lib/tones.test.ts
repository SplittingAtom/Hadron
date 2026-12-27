import { describe, expect, it } from "vitest";
import {
  decisionStatusTone,
  deployStatusTone,
  gateItemStateTone,
  gateStatusTone,
  laneLogKindTone,
  laneStatusTone,
  logKindTone,
  pill,
  priorityTone,
  runStatusTone,
  specStatusTone,
  swatch,
  ticketStatusTone,
  ticketTypeTone,
  waveStatusTone,
} from "./tones";

// Fixed Tailwind palette colours (bg-green-500 and the like) do not follow the
// theme. Everything here must be built from tokens.
const fixedPalette =
  /\b(red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|slate|gray|zinc|neutral|stone)-\d{2,3}\b/;

describe("tones", () => {
  it("uses theme tokens only", () => {
    for (const classes of [...Object.values(pill), ...Object.values(swatch)]) {
      expect(classes).not.toMatch(fixedPalette);
      expect(classes).not.toMatch(/#[0-9a-f]{3,8}/i);
    }
  });

  it("gives every tone a pill and a swatch", () => {
    expect(Object.keys(pill).sort()).toEqual(Object.keys(swatch).sort());
  });

  it("maps every status, type and priority to a known tone", () => {
    for (const map of [
      ticketStatusTone,
      specStatusTone,
      ticketTypeTone,
      priorityTone,
      logKindTone,
      decisionStatusTone,
      laneStatusTone,
      waveStatusTone,
      gateStatusTone,
      gateItemStateTone,
      deployStatusTone,
      runStatusTone,
      laneLogKindTone,
    ]) {
      for (const tone of Object.values(map)) {
        expect(pill[tone]).toBeTruthy();
      }
    }
  });

  it("gives each ticket status its own look", () => {
    const looks = Object.values(ticketStatusTone).map((tone) => pill[tone]);
    expect(new Set(looks).size).toBe(looks.length);
  });
});
