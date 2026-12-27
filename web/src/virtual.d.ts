// The release notes in release-notes/, checked and compiled by the build
// (build/plugins.ts), newest first.
declare module "virtual:release-notes" {
  import type { ReleaseNote } from "@/lib/release-note-format";
  const notes: ReleaseNote[];
  export default notes;
}
