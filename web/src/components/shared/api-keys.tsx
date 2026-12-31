import { useRef, useState, type ReactNode } from "react";
import { Bot, Check, Copy, KeyRound, Plus, RotateCw, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { useCreateKey, useDeleteKey, useProjectKeys, useRotateKey, useUpdateKey } from "@/hooks/use-projects";
import { useMay } from "@/hooks/use-role";
import { useMe } from "@/hooks/use-session";
import { buildAgentOnboarding, type OnboardingMode } from "@/lib/agent-onboarding";
import {
  TOOL_SETS,
  expiryFromDateInput,
  isKeyExpired,
  keyRoleTone,
  lastPersonalExpiry,
  ownerKeyCommand,
  todayDateInput,
} from "@/lib/api-keys";
import { copyText } from "@/lib/clipboard";
import { pill, type Tone } from "@/lib/tones";
import type { ApiKey, ApiKeyWithSecret, KeyAccess, Project, ToolSet } from "@/lib/types";
import { cn } from "@/lib/utils";

// The keys of a project, and the text that connects an agent with one. People
// who sign in have keys of their own, and a Project Admin also looks after the
// project's and may revoke anybody's. With nobody signed in there are the
// project's keys only, and they are in Project Settings.

function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
}

function Pill({ tone, title, children }: { tone: Tone; title?: string; children: ReactNode }) {
  return (
    <span
      className={cn("shrink-0 rounded-full border border-transparent px-2 py-0.5 text-xs font-medium", pill[tone])}
      title={title}
    >
      {children}
    </span>
  );
}

function CopyButton({ text, label, children }: { text: string; label?: string; children?: ReactNode }) {
  const [said, setSaid] = useState<"copied" | "failed" | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  async function copy() {
    // The parent is inside the dialog, which keeps the focus to itself.
    const copied = await copyText(text, button.current?.parentElement);
    setSaid(copied ? "copied" : "failed");
    if (copied) setTimeout(() => setSaid(null), 2000);
  }
  return (
    <span className="flex shrink-0 items-center gap-2">
      {said === "failed" && (
        <span role="alert" className="text-xs text-destructive">
          The browser blocked copying. Select the text and press Ctrl+C.
        </span>
      )}
      <Button ref={button} variant="outline" size="sm" aria-label={label} onClick={() => void copy()}>
        {said === "copied" ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
        {children && <span className="ml-1">{said === "copied" ? "Copied" : children}</span>}
      </Button>
    </span>
  );
}

/** What a person may do with the keys of a list. */
type Manage = "all" | "revoke";

interface KeyListProps {
  slug: string;
  keys: ApiKey[];
  manage: Manage;
  /** The key whose secret was just made, which is shown this once. */
  revealed: ApiKeyWithSecret | null;
  onReveal: (key: ApiKeyWithSecret | null) => void;
}

function KeyList({ slug, keys, manage, revealed, onReveal }: KeyListProps) {
  const may = useMay(slug);
  const update = useUpdateKey(slug);
  const rotate = useRotateKey(slug);
  const revoke = useDeleteKey(slug);
  const [asked, setAsked] = useState<{ id: string; what: "rotate" | "revoke" } | null>(null);
  const refused = update.error ?? rotate.error ?? revoke.error;

  function ask(id: string, what: "rotate" | "revoke") {
    rotate.reset();
    revoke.reset();
    setAsked({ id, what });
  }

  function confirm(id: string) {
    if (asked?.what === "rotate") {
      rotate.mutate(id, {
        onSuccess: (key) => {
          onReveal(key);
          setAsked(null);
        },
      });
      return;
    }
    revoke.mutate(id, {
      onSuccess: () => {
        setAsked(null);
        if (revealed?.id === id) onReveal(null);
      },
    });
  }

  function actions(k: ApiKey) {
    if (asked?.id === k.id) {
      const rotating = asked.what === "rotate";
      const pending = rotate.isPending || revoke.isPending;
      return (
        <>
          <Button variant="ghost" size="sm" onClick={() => setAsked(null)}>
            Cancel
          </Button>
          <Button variant="destructive" size="sm" disabled={pending} onClick={() => confirm(k.id)}>
            {rotating ? (pending ? "Rotating…" : "Confirm") : pending ? "Revoking…" : "Revoke"}
          </Button>
        </>
      );
    }
    if (k.role === "owner" && !may.signedIn) {
      // The web UI sends no key, and only an owner key may rotate or revoke one.
      return (
        <p className="max-w-40 text-right text-xs text-muted-foreground">
          Rotated and revoked through the API, with an owner key
        </p>
      );
    }
    // A project keeps one key of its own. People may have none.
    const last = !k.owner_id && keys.length <= 1;
    return (
      <>
        {/* Nobody gets the secret of an owner key here, or of another person's. */}
        {manage === "all" && k.role !== "owner" && (
          <Button
            variant="outline"
            size="sm"
            title="Rotate secret"
            aria-label={`Rotate ${k.name}`}
            onClick={() => ask(k.id, "rotate")}
          >
            <RotateCw className="h-4 w-4" />
          </Button>
        )}
        <Button
          variant="outline"
          size="sm"
          title={last ? "A project must keep at least one key" : "Revoke key"}
          aria-label={`Revoke ${k.name}`}
          disabled={last}
          onClick={() => ask(k.id, "revoke")}
        >
          <Trash2 className="h-4 w-4" />
        </Button>
      </>
    );
  }

  return (
    <div className="space-y-2">
      {keys.map((k) => {
        const expired = isKeyExpired(k);
        return (
          <div key={k.id} className="rounded-md border p-3">
            <div className="flex items-start justify-between gap-3">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <p className="truncate text-sm font-medium">{k.name}</p>
                  {!k.owner_id && (
                    <Pill tone={keyRoleTone[k.role] ?? "neutral"} title={`Role: ${k.role}`}>
                      {k.role}
                    </Pill>
                  )}
                  {k.access === "viewer" && <Pill tone="neutral">read-only</Pill>}
                  {expired && <Pill tone="danger">expired</Pill>}
                </div>
                {manage === "revoke" && (
                  <p className="truncate text-xs">Belongs to {k.owner_name || "somebody with no name"}</p>
                )}
                <p className="truncate font-mono text-xs text-muted-foreground">{k.key_prefix}…</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  Created {formatDate(k.created_at)}
                  {" · "}
                  {k.last_used_at ? `last used ${formatDate(k.last_used_at)}` : "never used"}
                </p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {k.agent_id ? (
                    <>
                      Agent <span className="font-mono">{k.agent_id}</span>
                    </>
                  ) : (
                    "No agent label"
                  )}
                  {" · "}
                  {k.expires_at ? `${expired ? "expired" : "expires"} ${formatDate(k.expires_at)}` : "no expiry"}
                </p>
                {manage === "revoke" || k.role === "owner" || k.access === "viewer" ? (
                  <p className="mt-0.5 text-xs text-muted-foreground">MCP tools: {k.tool_set}</p>
                ) : (
                  <label className="mt-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                    MCP tools
                    <select
                      className="h-7 rounded-md border border-input bg-transparent px-1 text-xs disabled:opacity-50"
                      aria-label={`MCP tools of ${k.name}`}
                      value={k.tool_set}
                      disabled={update.isPending}
                      onChange={(e) => update.mutate({ id: k.id, tool_set: e.target.value as ToolSet })}
                    >
                      {TOOL_SETS.map((set) => (
                        <option key={set.value} value={set.value}>
                          {set.label}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
              </div>
              <div className="flex shrink-0 gap-1">{actions(k)}</div>
            </div>

            {revealed?.id === k.id && (
              <div className="mt-3 space-y-1">
                <div className="flex items-center gap-2">
                  <code className="min-w-0 flex-1 overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
                    {revealed.api_key}
                  </code>
                  <CopyButton text={revealed.api_key} label="Copy the key" />
                </div>
                <p className="text-xs text-muted-foreground">
                  Copy this now — it cannot be shown again. Set it as HADRON_API_KEY for this agent.
                </p>
              </div>
            )}
          </div>
        );
      })}
      {refused && (
        <p role="alert" className="text-sm text-destructive">
          {refused.message}
        </p>
      )}
    </div>
  );
}

const fieldStyle = "h-9 rounded-md border border-input bg-transparent px-2 text-sm disabled:opacity-50";

interface CreateKeyProps {
  slug: string;
  personal: boolean;
  /** Only a read-only key can be made: all a Viewer may have. */
  readOnly: boolean;
  onReveal: (key: ApiKeyWithSecret) => void;
}

// Makes a key. The limits are the server's to say, and its refusal names them.
function CreateKey({ slug, personal, readOnly, onReveal }: CreateKeyProps) {
  const create = useCreateKey(slug);
  const [name, setName] = useState("");
  const [agent, setAgent] = useState("");
  const [chosen, setChosen] = useState<KeyAccess>("contributor");
  const [tools, setTools] = useState<ToolSet>("core");
  const [expiry, setExpiry] = useState("");
  const access = readOnly ? "viewer" : chosen;
  // Two forms can be on the page, so each says which keys it is for.
  const of = personal ? "of your key" : "of the new key";

  function submit() {
    if (name.trim() === "" || create.isPending) return;
    create.mutate(
      {
        name: name.trim(),
        personal: personal || undefined,
        access,
        agent_id: agent.trim() || undefined,
        // The other sets have tools that write.
        tool_set: access === "viewer" ? "reader" : tools,
        expires_at: expiryFromDateInput(expiry),
      },
      {
        onSuccess: (key) => {
          onReveal(key);
          setName("");
          setAgent("");
          setChosen("contributor");
          setTools("core");
          setExpiry("");
        },
      },
    );
  }

  return (
    <form
      className="space-y-2"
      aria-label={personal ? "Create a key of your own" : "Create a key of the project"}
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <div className="flex flex-wrap items-start gap-2">
        <Input
          className="min-w-48 flex-1"
          aria-label={personal ? "Name of your key" : "New key name"}
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={personal ? "Name (e.g. laptop)" : "New key name (e.g. planner-agent)"}
          maxLength={100}
        />
        <Input
          className="w-40"
          aria-label={personal ? "Agent label of your key" : "Agent label"}
          value={agent}
          onChange={(e) => setAgent(e.target.value)}
          placeholder="Agent label (optional)"
          maxLength={100}
        />
        {!readOnly && (
          <select
            className={fieldStyle}
            aria-label={`Access ${of}`}
            value={access}
            onChange={(e) => setChosen(e.target.value as KeyAccess)}
          >
            <option value="contributor">Read and write</option>
            <option value="viewer">Read-only</option>
          </select>
        )}
        {access !== "viewer" && (
          <select
            className={fieldStyle}
            aria-label={`MCP tools ${of}`}
            title="The Hadron tools an agent with this key sees over MCP"
            value={tools}
            onChange={(e) => setTools(e.target.value as ToolSet)}
          >
            {TOOL_SETS.map((set) => (
              <option key={set.value} value={set.value}>
                {set.label}
              </option>
            ))}
          </select>
        )}
        <Input
          className="w-40"
          type="date"
          aria-label={personal ? "Your key expires on" : "Expires on"}
          title="Expires on (optional)"
          value={expiry}
          min={todayDateInput()}
          max={personal ? lastPersonalExpiry() : undefined}
          onChange={(e) => setExpiry(e.target.value)}
        />
        <Button type="submit" disabled={name.trim() === "" || create.isPending}>
          <Plus className="mr-1 h-4 w-4" />
          {create.isPending ? "Creating…" : personal ? "Create Your Key" : "Create Key"}
        </Button>
      </div>
      {personal && (
        <p className="text-xs text-muted-foreground">
          {readOnly && "You are a Viewer here, so your keys are read-only. "}
          Without a date the key expires after 90 days. It can last a year at most.
        </p>
      )}
      {create.isError && (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      )}
    </form>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-3" aria-label={title}>
      <h3 className="flex items-center gap-1.5 text-sm font-medium">
        <KeyRound className="h-4 w-4" aria-hidden="true" />
        {title}
      </h3>
      {children}
    </section>
  );
}

const help = "text-xs text-muted-foreground";

function AgentSetup({ project, secret }: { project: Project; secret: string | null }) {
  const [mode, setMode] = useState<OnboardingMode>("mcp");
  const text = buildAgentOnboarding(project, secret, mode);
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="flex items-center gap-1.5 text-sm font-medium">
          <Bot className="h-4 w-4" />
          Agent Onboarding
        </p>
        <div className="flex items-center gap-2">
          <Tabs value={mode} onValueChange={(v) => setMode(v as OnboardingMode)}>
            <TabsList className="h-8">
              <TabsTrigger value="mcp" aria-controls="agent-setup" className="px-3 text-xs">
                MCP
              </TabsTrigger>
              <TabsTrigger value="rest" aria-controls="agent-setup" className="px-3 text-xs">
                REST API
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <CopyButton text={text}>Copy</CopyButton>
        </div>
      </div>
      <p className={help}>
        Paste this into a coding agent's prompt or CLAUDE.md to connect it to this project.
        {mode === "mcp"
          ? " MCP gives the agent Hadron's tools, with nothing to install."
          : " REST is curl-only — lowest token overhead, nothing to install."}
        {!secret && " Create or rotate a key above to embed a working API key."}
      </p>
      <Textarea
        id="agent-setup"
        aria-label="Setup text for a coding agent"
        readOnly
        value={text}
        onFocus={(e) => e.target.select()}
        rows={12}
        className="font-mono text-xs"
      />
    </div>
  );
}

/** The keys this person may know of, by whose they are, and the agent setup text. */
export function ApiKeys({ project }: { project: Project }) {
  const { slug } = project;
  const may = useMay(slug);
  const { data: me } = useMe();
  const { data: keys, error } = useProjectKeys(slug);
  const [revealed, setRevealed] = useState<ApiKeyWithSecret | null>(null);
  const list = { slug, revealed, onReveal: setRevealed };

  const mine = keys?.filter((k) => k.owner_id && k.owner_id === me?.user?.id) ?? [];
  const projects = keys?.filter((k) => !k.owner_id) ?? [];
  const others = keys?.filter((k) => k.owner_id && k.owner_id !== me?.user?.id) ?? [];

  return (
    // min-w-0: a dialog is a grid, and a long key name would widen it.
    <div className="min-w-0 space-y-4">
      {!keys && !error && <p className={help}>Loading keys…</p>}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          Failed to load keys: {error.message}
        </p>
      )}

      {may.signedIn && (
        <Section title="Your keys">
          <p className={help}>
            For your own agents: one key each. A key never does more than you may in this project, and stops
            working while you have no access to it. No key approves, deletes or changes settings: that takes a
            person. The key is shown once, when you create or rotate it.
          </p>
          {keys && mine.length === 0 && <p className="text-sm text-muted-foreground">You have no keys here.</p>}
          <KeyList {...list} keys={mine} manage="all" />
          <CreateKey slug={slug} personal readOnly={!may.work} onReveal={setRevealed} />
        </Section>
      )}

      {may.admin && (
        <>
          {may.signedIn && <Separator />}
          <Section title={may.signedIn ? "The project's keys" : "API Keys"}>
            <p className={help}>
              {may.signedIn
                ? "For what belongs to the project and not to one person, such as a build job. They keep working when whoever made them leaves. "
                : "Give each agent its own named key. "}
              A secret is shown only once — when created or rotated. Rotating invalidates the old secret; revoking
              disables the key immediately. A key past its expiry is refused; rotating does not extend it.
            </p>
            <KeyList {...list} keys={projects} manage="all" />
            <CreateKey slug={slug} personal={false} readOnly={false} onReveal={setRevealed} />
            {!may.signedIn && (
              <>
                <p className={help}>
                  Keys created here are agent keys. An owner key, which the owner-only actions ask for, cannot be
                  created in the browser: the first one is created on the server, and an owner key can create more
                  through the API.
                </p>
                <code className="block overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
                  {ownerKeyCommand(slug)}
                </code>
              </>
            )}
          </Section>
        </>
      )}

      {may.signedIn && may.admin && (
        <>
          <Separator />
          <Section title="Other people's keys">
            <p className={help}>
              You can revoke these, which stops them at once. Only their owner can rotate or change one.
            </p>
            {keys && others.length === 0 && <p className="text-sm text-muted-foreground">Nobody else has a key here.</p>}
            <KeyList {...list} keys={others} manage="revoke" />
          </Section>
        </>
      )}

      <Separator />
      <AgentSetup project={project} secret={revealed?.api_key ?? null} />
    </div>
  );
}

/** The keys of a project for somebody signed in, whatever their role. */
export function ApiKeysDialog({ project }: { project: Project }) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <button className="rounded-md p-2 hover:bg-accent" aria-label="API keys" title="API keys">
          <KeyRound className="h-5 w-5 text-muted-foreground" />
        </button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] sm:max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>API Keys</DialogTitle>
          <DialogDescription>
            Keys let agents and tools work in <span className="font-mono">{project.slug}</span>.
          </DialogDescription>
        </DialogHeader>
        <ApiKeys project={project} />
      </DialogContent>
    </Dialog>
  );
}
