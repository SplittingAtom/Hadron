import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

interface Choice {
  id: string;
  name: string;
}

// The menu that files a ticket under a spec or a sub-project. `value` is an id
// or "none". It is left out in a project that has none to choose, and says so
// while the list is on its way or could not be read.
export function RecordSelect({
  what,
  optional,
  choices,
  error,
  onRetry,
  current,
  value,
  onChange,
}: {
  what: "spec" | "sub-project";
  optional?: boolean;
  // Undefined until the list has been read.
  choices?: Choice[];
  error: Error | null;
  onRetry: () => void;
  // The one the ticket is in, which a list that is still to come, or that
  // leaves a deleted spec out, does not name.
  current?: Choice;
  value: string;
  onChange: (value: string) => void;
}) {
  if (choices?.length === 0 && !current) return null;
  const label = what === "spec" ? "Spec" : "Sub-project";
  return (
    <div className="min-w-0">
      <p className="mb-1 text-sm font-medium">
        {label}
        {optional && " (optional)"}
      </p>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger aria-label={label}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="none">No {what}</SelectItem>
          {current && !choices?.some((c) => c.id === current.id) && (
            <SelectItem value={current.id}>{current.name}</SelectItem>
          )}
          {choices?.map((c) => (
            <SelectItem key={c.id} value={c.id}>
              {c.name}
            </SelectItem>
          ))}
          {!choices && !error && (
            <SelectItem value="loading" disabled>
              Loading {what}s...
            </SelectItem>
          )}
        </SelectContent>
      </Select>
      {!choices && error && (
        <div role="alert" className="mt-1 flex flex-wrap items-center gap-2 text-sm text-status-error">
          The {what}s could not be read: {error.message}
          <Button type="button" variant="outline" size="sm" onClick={onRetry}>
            Retry
          </Button>
        </div>
      )}
    </div>
  );
}
