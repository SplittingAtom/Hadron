// What a valid project code is. The server decides (ValidProjectCode in
// internal/models/project.go); this repeats its rule so the create form can
// say so before sending.
const PROJECT_CODE_PATTERN = /^[A-Z][A-Z0-9]{1,9}$/;

export const PROJECT_CODE_RULE = "Use 2 to 10 capital letters and digits, starting with a letter.";

export function isValidProjectCode(code: string): boolean {
  return PROJECT_CODE_PATTERN.test(code);
}
