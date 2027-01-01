import type { ProjectSettings, RunOverdueMinutes } from "@/lib/types";

/**
 * The workflow settings of a project as the settings dialog edits them: the
 * switches and the thresholds, each threshold as the text of its field.
 *
 * The rules (the defaults, 1 to 10080 minutes) are the server's, in
 * internal/models/project_settings.go. The defaults are repeated here only
 * for a project read from a server that does not return them; the range is
 * not checked here, so a refusal is the server's and says what it expects.
 */
export interface WorkflowForm {
  mergedMeansDone: boolean;
  coordinatorNotes: boolean;
  laneStale: string;
  overdue: Record<RunRole, string>;
}

export const RUN_ROLES = ["implementer", "reviewer", "chore", "other"] as const;
export type RunRole = (typeof RUN_ROLES)[number];

export const DEFAULT_LANE_STALE_MINUTES = 30;
export const DEFAULT_RUN_OVERDUE_MINUTES: Record<RunRole, number> = {
  implementer: 120,
  reviewer: 45,
  chore: 30,
  other: 60,
};

/** The agent cap of a new lane in a project whose owner set none. */
export const DEFAULT_AGENT_CAP = 3;

/**
 * The agent cap a new lane of the project gets. The workflow form does not
 * send it: only an owner key changes it, through its own control.
 */
export function defaultAgentCap(settings: ProjectSettings | undefined): number {
  return settings?.default_agent_cap ?? DEFAULT_AGENT_CAP;
}

/** Whether the project's memories are coordinator's notes. */
export function keepsNotes(settings: ProjectSettings | undefined): boolean {
  return settings?.coordinator_notes ?? false;
}

export function workflowForm(settings: ProjectSettings | undefined): WorkflowForm {
  const overdue = {} as Record<RunRole, string>;
  for (const role of RUN_ROLES) {
    overdue[role] = String(
      settings?.run_overdue_minutes?.[role] ?? DEFAULT_RUN_OVERDUE_MINUTES[role],
    );
  }
  return {
    mergedMeansDone: settings?.merged_means_done ?? false,
    coordinatorNotes: keepsNotes(settings),
    laneStale: String(settings?.lane_stale_minutes ?? DEFAULT_LANE_STALE_MINUTES),
    overdue,
  };
}

/** Whether a threshold field holds a number that can be sent. */
export function isNumberText(text: string): boolean {
  return text.trim() !== "" && Number.isFinite(Number(text));
}

/**
 * The settings to send for a form, or null while a threshold field is empty
 * or is not a number. Every setting of the form is sent, so the server checks
 * each one.
 */
export function workflowSettings(form: WorkflowForm): ProjectSettings | null {
  if (!isNumberText(form.laneStale)) return null;
  const overdue: RunOverdueMinutes = {};
  for (const role of RUN_ROLES) {
    if (!isNumberText(form.overdue[role])) return null;
    overdue[role] = Number(form.overdue[role]);
  }
  return {
    merged_means_done: form.mergedMeansDone,
    coordinator_notes: form.coordinatorNotes,
    lane_stale_minutes: Number(form.laneStale),
    run_overdue_minutes: overdue,
  };
}
