// What a valid sub-project slug is. The server decides (ValidSubProjectSlug in
// internal/models/project.go, and a limit of 100 characters); this repeats its
// rule so the create form can say so before sending. The form that creates a
// project holds its slug to the same rule: a slug with a slash or a question
// mark in it is an address that does not open.
const SUB_PROJECT_SLUG_PATTERN = /^[a-z0-9]+(-[a-z0-9]+)*$/;
const SUB_PROJECT_SLUG_MAX = 100;

export const SUB_PROJECT_SLUG_RULE =
  "Use lower-case letters and digits, in words joined by single hyphens, 100 characters at most.";

export function isValidSubProjectSlug(slug: string): boolean {
  return slug.length <= SUB_PROJECT_SLUG_MAX && SUB_PROJECT_SLUG_PATTERN.test(slug);
}

// The slug a create form proposes for a name: "Backend API" is backend-api, and
// "Café" is cafe. A name without Latin letters and digits gives none.
export function slugFromName(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/(^-|-$)/g, "")
    .slice(0, SUB_PROJECT_SLUG_MAX)
    .replace(/-$/, "");
}
