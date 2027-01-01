import { useQuery } from "@tanstack/react-query";
import { usePageTitle } from "@/hooks/use-page-title";
import { onboarding } from "@/lib/api";
import { Card, CardContent } from "@/components/ui/card";
import { Markdown } from "@/components/shared/markdown";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import { BookOpen } from "lucide-react";

export function OnboardingPage() {
  usePageTitle("Onboarding guide");
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["onboarding"],
    queryFn: onboarding.get,
  });

  if (isLoading) return <Loading message="Loading onboarding guide..." />;
  if (error) return <ErrorMessage message={(error as Error).message} onRetry={() => refetch()} />;
  if (!data) return null;

  const content = data.data.content;

  return (
    <div className="mx-auto max-w-4xl px-4 py-6 sm:px-6 sm:py-12">
      <div className="mb-6 flex items-center gap-2">
        <BookOpen className="h-6 w-6" />
        <h1 className="text-2xl font-bold">Onboarding Guide</h1>
      </div>
      <Card>
        <CardContent className="py-6">
          <Markdown>{content}</Markdown>
        </CardContent>
      </Card>
    </div>
  );
}
