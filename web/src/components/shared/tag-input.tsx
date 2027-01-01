import { useId, useState } from "react";
import { X } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { useTicketSummary } from "@/hooks/use-tickets";
import { newTags } from "@/lib/tags";

// A ticket's tags, each with a button that takes it off, and a field that adds
// more: Enter, a comma or leaving the field adds what was typed. The project's
// own tags are offered while typing.
export function TagInput({
  slug,
  tags,
  onAdd,
  onRemove,
}: {
  slug: string;
  tags: string[];
  onAdd: (tags: string[]) => void;
  onRemove: (tag: string) => void;
}) {
  const listId = useId();
  const [text, setText] = useState("");
  // The project's tags are read when somebody goes to add one, not before.
  const [used, setUsed] = useState(false);
  const { data: summary } = useTicketSummary(slug, undefined, used);
  const known = Object.keys(summary?.by_label ?? {}).sort();

  function add(typed: string) {
    setText("");
    const added = newTags(typed, tags, known);
    if (added.length > 0) onAdd(added);
  }

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      {tags.map((tag) => (
        <Badge key={tag} variant="secondary" className="max-w-full">
          <span className="truncate">{tag}</span>
          <button
            type="button"
            aria-label={`Remove tag ${tag}`}
            onClick={() => onRemove(tag)}
            className="-mr-1 flex shrink-0 items-center justify-center rounded-full p-0.5 pointer-coarse:size-6 hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
          >
            <X className="h-3 w-3" />
          </button>
        </Badge>
      ))}
      <Input
        aria-label="Add a tag"
        placeholder="Add a tag..."
        className="h-8 w-40"
        list={listId}
        maxLength={255}
        value={text}
        onFocus={() => setUsed(true)}
        onBlur={() => add(text)}
        onChange={(e) => {
          if (e.target.value.includes(",")) add(e.target.value);
          else setText(e.target.value);
        }}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
          e.preventDefault();
          add(text);
        }}
      />
      <datalist id={listId}>
        {known
          .filter((tag) => !tags.includes(tag))
          .map((tag) => (
            <option key={tag} value={tag} />
          ))}
      </datalist>
    </div>
  );
}
