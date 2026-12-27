import { describe, expect, it } from "vitest";
import type {
  ApiKeyCreateRequest,
  DecisionAnswerRequest,
  DecisionListParams,
  ProjectUpdateRequest,
  SpecCreateRequest,
  SpecUpdateRequest,
  SubProjectUpdateRequest,
  TicketCreateRequest,
  TicketListParams,
  TicketTransitionRequest,
  TicketUpdateRequest,
} from "./types";

// The request types list what each endpoint accepts, so a field the server
// refuses does not compile. The checks here are made by the compiler: `npm
// run build` type-checks this file, and a @ts-expect-error line that stops
// being an error fails it. Each one is a mistake the old types
// (Partial<Ticket> and the like) let through.
//
// TypeScript makes this check for an object literal, which is how every caller
// builds a body. A variable of a wider type (a whole Ticket, say) still fits
// a request type whose fields are all optional, so a body is built field by
// field, never by passing a record back.

export const refused = {
  updateStatus: {
    title: "Renamed",
    // @ts-expect-error the status changes through a transition, not PATCH
    status: "done",
  } satisfies TicketUpdateRequest,
  updateServerFields: {
    // @ts-expect-error assigned_to is set by a claim
    assigned_to: "claude",
  } satisfies TicketUpdateRequest,
  createWithId: {
    title: "New",
    description: "",
    // @ts-expect-error the server assigns the id
    id: "t1",
  } satisfies TicketCreateRequest,
  createDone: {
    title: "New",
    description: "",
    // @ts-expect-error a ticket is created in backlog or ready
    status: "done",
  } satisfies TicketCreateRequest,
  specStatus: {
    // @ts-expect-error a spec's status changes through a transition
    status: "approved",
  } satisfies SpecUpdateRequest,
  specWithoutAuthor: {
    title: "Spec",
    description: "",
    // @ts-expect-error author is required
  } satisfies SpecCreateRequest,
  projectSlug: {
    // @ts-expect-error a project's slug does not change
    slug: "other",
  } satisfies ProjectUpdateRequest,
  subProjectSlug: {
    // @ts-expect-error a sub-project's slug does not change
    slug: "other",
  } satisfies SubProjectUpdateRequest,
  keyPrefix: {
    name: "agent",
    // @ts-expect-error the server derives the prefix
    key_prefix: "hdn_",
  } satisfies ApiKeyCreateRequest,
  transitionStatus: {
    // @ts-expect-error not a ticket status
    status: "closed",
  } satisfies TicketTransitionRequest,
  listLimit: {
    // @ts-expect-error the list is paged with per_page, not limit
    limit: "500",
  } satisfies TicketListParams,
  listSort: {
    // @ts-expect-error not a column the list sorts by
    sort: "cost",
  } satisfies TicketListParams,
  answerWithoutDecider: {
    chosen: "keep",
    // @ts-expect-error decided_by is required: the server never guesses it
  } satisfies DecisionAnswerRequest,
  answerRecordedBy: {
    chosen: "keep",
    decided_by: "chris",
    // @ts-expect-error the server records who entered the answer
    recorded_by: "chris",
  } satisfies DecisionAnswerRequest,
  decisionStatus: {
    // @ts-expect-error not a decision status
    status: "answered",
  } satisfies DecisionListParams,
};

describe("request types", () => {
  it("accept what the server accepts", () => {
    const update: TicketUpdateRequest = { sub_project_id: null, spec_id: null, labels: [] };
    const create: TicketCreateRequest = {
      title: "New",
      description: "",
      status: "ready",
      blocked_by: ["HDN-1"],
      links: [{ ticket_id: "HDN-2", link_type: "related" }],
    };
    const list: TicketListParams = { status: "ready,backlog", sort: "updated_at", order: "desc", per_page: "200" };
    expect(JSON.parse(JSON.stringify(update))).toEqual({ sub_project_id: null, spec_id: null, labels: [] });
    expect(Object.keys(create)).toContain("links");
    expect(Object.keys(list)).toHaveLength(4);
  });
});
