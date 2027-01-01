import { useState } from "react";
import { Link } from "react-router-dom";
import { usePageTitle } from "@/hooks/use-page-title";
import { useArchivedProjects, useCreateProject, useProjects } from "@/hooks/use-projects";
import { useMe } from "@/hooks/use-session";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { isValidProjectCode, PROJECT_CODE_RULE } from "@/lib/project-code";
import { isValidSubProjectSlug, slugFromName, SUB_PROJECT_SLUG_RULE } from "@/lib/sub-project-slug";
import { ErrorMessage } from "@/components/shared/error-message";
import { ThemeToggle } from "@/components/shared/theme-toggle";
import { ProvisioningKeysDialog } from "@/components/shared/provisioning-keys";
import { UnsignedCallersDialog } from "@/components/shared/unsigned-callers";
import { AuditLogDialog } from "@/components/shared/audit-log";
import { AccountMenu } from "@/components/shared/account-menu";
import { WhatsNewButton } from "@/components/shared/whats-new";
import { Atom, Plus, FolderOpen, BookOpen, Lightbulb, Radio } from "lucide-react";

export function ProjectListPage() {
  usePageTitle("Projects");
  const { data: projectList, isLoading, error, refetch } = useProjects();
  const createMutation = useCreateProject();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  // The address somebody typed; until then it follows from the name.
  const [typedSlug, setTypedSlug] = useState<string | null>(null);
  const [code, setCode] = useState("");
  const [createdKey, setCreatedKey] = useState("");
  // Somebody signed in creates projects as a Hadron Admin, and finds the
  // archived ones here.
  const { data: me } = useMe();
  const siteAdmin = me?.user?.site_role === "admin";
  const mayCreate = !me?.user || siteAdmin;
  const { data: archived, error: archivedError } = useArchivedProjects(siteAdmin);
  const codeValid = isValidProjectCode(code);
  const slug = typedSlug ?? slugFromName(name);
  const slugValid = isValidSubProjectSlug(slug);
  const nameGiven = name.trim() !== "";
  // No address can be made from the name, or the one typed would not open.
  const slugRefused = !slugValid && (typedSlug !== null || nameGiven);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next) return;
    // The key is shown once. A request still on its way is let finish: its key
    // has not been shown yet.
    setCreatedKey("");
    if (!createMutation.isPending) createMutation.reset();
  }

  function handleCreate() {
    createMutation.mutate(
      { name: name.trim(), slug, code },
      {
        onSuccess: (res) => {
          setCreatedKey(res.api_key);
          setName("");
          setTypedSlug(null);
          setCode("");
        },
      },
    );
  }

  return (
    <div className="mx-auto max-w-4xl px-4 py-6 sm:px-6 sm:py-12">
      <div className="mb-8 flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <div className="flex items-center gap-3">
          <Atom className="h-8 w-8 text-primary" />
          <h1 className="text-3xl font-bold">Hadron</h1>
        </div>
        <div className="flex flex-wrap gap-2 max-sm:-mx-2 max-sm:gap-x-1">
          <WhatsNewButton />
          <ThemeToggle />
          <AccountMenu />
          <Link to="/activity">
            <Button variant="ghost" size="sm" title="Agent activity across all projects">
              <Radio className="h-4 w-4 sm:mr-2" />
              <span className="max-sm:sr-only">Live</span>
            </Button>
          </Link>
          <Link to="/suggestions">
            <Button variant="ghost" size="sm">
              <Lightbulb className="h-4 w-4 sm:mr-2" />
              <span className="max-sm:sr-only">Suggestions</span>
            </Button>
          </Link>
          <Link to="/onboarding">
            <Button variant="ghost" size="sm">
              <BookOpen className="h-4 w-4 sm:mr-2" />
              <span className="max-sm:sr-only">Guide</span>
            </Button>
          </Link>
          {mayCreate && (
          <Dialog open={open} onOpenChange={handleOpenChange}>
            <DialogTrigger asChild>
              <Button size="sm">
                <Plus className="mr-2 h-4 w-4" />
                New Project
              </Button>
            </DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Create Project</DialogTitle>
              </DialogHeader>
              {createdKey ? (
                <div className="space-y-4">
                  <p className="text-sm text-muted-foreground">
                    Project created. Save this API key — it will only be shown once:
                  </p>
                  <code className="block break-all rounded bg-muted p-3 text-sm">
                    {createdKey}
                  </code>
                  <Button onClick={() => handleOpenChange(false)} className="w-full">
                    Done
                  </Button>
                </div>
              ) : (
                <div className="space-y-4">
                  <Input
                    placeholder="Project name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                  <div className="space-y-1">
                    <Input
                      aria-label="Address"
                      aria-invalid={slugRefused}
                      aria-describedby="project-address-rule"
                      placeholder="Address, for example my-app"
                      value={slug}
                      onChange={(e) => setTypedSlug(e.target.value)}
                      required
                      className="font-mono"
                    />
                    <p
                      id="project-address-rule"
                      className={`text-xs [overflow-wrap:anywhere] ${slugRefused ? "text-destructive" : "text-muted-foreground"}`}
                    >
                      {slugValid ? (
                        <>
                          The project opens at <span className="font-mono">/projects/{slug}</span>. This cannot be changed later.
                        </>
                      ) : slugRefused && typedSlug === null ? (
                        `The name has no letters a to z or digits to make an address from, so type one. ${SUB_PROJECT_SLUG_RULE}`
                      ) : (
                        `The project's address, made from its name. ${SUB_PROJECT_SLUG_RULE}`
                      )}
                    </p>
                  </div>
                  <div className="space-y-1">
                    <Input
                      aria-label="Code"
                      aria-invalid={code !== "" && !codeValid}
                      placeholder="Code, for example APP"
                      value={code}
                      onChange={(e) => setCode(e.target.value.toUpperCase())}
                      maxLength={10}
                      required
                      className="font-mono"
                    />
                    <p
                      className={
                        code !== "" && !codeValid
                          ? "text-xs text-destructive"
                          : "text-xs text-muted-foreground"
                      }
                    >
                      Required. Tickets are numbered from it: {codeValid ? code : "APP"}-1,{" "}
                      {codeValid ? code : "APP"}-2. {PROJECT_CODE_RULE}
                    </p>
                  </div>
                  {createMutation.isError && (
                    <p role="alert" className="text-sm text-destructive">
                      {createMutation.error.message}
                    </p>
                  )}
                  <Button
                    onClick={handleCreate}
                    disabled={!nameGiven || !slugValid || !codeValid || createMutation.isPending}
                    className="w-full"
                  >
                    Create
                  </Button>
                </div>
              )}
            </DialogContent>
          </Dialog>
          )}
        </div>
      </div>

      {isLoading ? (
        <p className="text-muted-foreground">Loading projects...</p>
      ) : error && !projectList ? (
        <ErrorMessage message={error.message} onRetry={() => refetch()} />
      ) : !projectList?.length ? (
        <Card>
          <CardContent className="flex flex-col items-center py-12">
            <FolderOpen className="mb-4 h-12 w-12 text-muted-foreground" />
            <p className="text-lg font-medium">No projects yet</p>
            <p className="text-sm text-muted-foreground">
              {mayCreate
                ? "Create your first project to get started."
                : "You see the projects you are a member of. Ask a Project Admin to add you."}
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {projectList.map((p) => (
            <Link key={p.id} to={`/projects/${p.slug}`} className="min-w-0">
              <Card className="h-full">
                <CardHeader>
                  <CardTitle>{p.name}</CardTitle>
                  {p.no_admin && <p className="text-xs text-status-warning">No Project Admin yet: add one in its settings</p>}
                </CardHeader>
                <CardContent>
                  <p className="text-sm text-muted-foreground">
                    {p.description || p.slug}
                  </p>
                  {p.repository && (
                    <p className="mt-1 truncate text-xs text-muted-foreground">
                      {p.repository}
                    </p>
                  )}
                </CardContent>
              </Card>
            </Link>
          ))}
        </div>
      )}

      {archivedError && !archived && (
        <p role="alert" className="mt-10 text-sm text-status-error">
          The archived projects could not be read: {archivedError.message}
        </p>
      )}
      {siteAdmin && archived && archived.length > 0 && (
        <section aria-labelledby="archived-projects" className="mt-10">
          <h2 id="archived-projects" className="mb-2 text-lg font-semibold">
            Archived
          </h2>
          <ul className="space-y-1 text-sm">
            {archived.map((p) => (
              <li key={p.id}>
                <Link to={`/projects/${p.slug}`} className="text-primary hover:underline">
                  {p.name}
                </Link>{" "}
                <span className="text-muted-foreground">
                  since {new Date(p.archived_at!).toLocaleDateString(undefined, { dateStyle: "medium" })}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      {siteAdmin && (
        <div className="mt-10 flex flex-wrap gap-2">
          <ProvisioningKeysDialog />
          <UnsignedCallersDialog />
          <AuditLogDialog />
        </div>
      )}
    </div>
  );
}
