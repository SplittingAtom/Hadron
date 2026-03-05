import { AlertTriangle } from "lucide-react";
import { Card, CardContent } from "@/components/ui/card";
import { Button } from "@/components/ui/button";

export function ErrorMessage({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <Card className="border-destructive/50">
      <CardContent className="flex items-center gap-3 py-4">
        <AlertTriangle className="h-5 w-5 shrink-0 text-destructive" />
        <span className="text-sm">{message}</span>
        {onRetry && (
          <Button variant="outline" size="sm" onClick={onRetry} className="ml-auto">
            Retry
          </Button>
        )}
      </CardContent>
    </Card>
  );
}
