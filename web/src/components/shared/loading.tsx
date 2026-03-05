import { Loader2 } from "lucide-react";

export function Loading({ message = "Loading..." }: { message?: string }) {
  return (
    <div className="flex items-center gap-2 py-8 text-muted-foreground">
      <Loader2 className="h-4 w-4 animate-spin" />
      <span>{message}</span>
    </div>
  );
}
