import { useState } from "react";
import { useParams } from "react-router-dom";
import { useAnalytics } from "@/hooks/use-analytics";
import { analytics } from "@/lib/api";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import { CostSplitBar, CostSplitText } from "@/components/shared/cost-split";
import { rowSplit } from "@/lib/cost";
import { BarChart3, Download } from "lucide-react";

export function AnalyticsPage() {
  const { slug } = useParams<{ slug: string }>();
  const [days, setDays] = useState(30);
  const { data: summary, isLoading, error, refetch } = useAnalytics(slug!, days);

  if (isLoading) return <Loading message="Loading analytics..." />;
  if (error) return <ErrorMessage message={error.message} onRetry={() => refetch()} />;
  if (!summary) return null;

  function handleExport() {
    const url = analytics.exportUrl(slug!);
    const a = document.createElement("a");
    fetch(url)
      .then((res) => res.blob())
      .then((blob) => {
        a.href = URL.createObjectURL(blob);
        a.download = `${slug}-tickets.csv`;
        a.click();
        URL.revokeObjectURL(a.href);
      });
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <BarChart3 className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Analytics</h2>
        </div>
        <div className="flex items-center gap-2">
          <Select value={String(days)} onValueChange={(v) => setDays(Number(v))}>
            <SelectTrigger className="w-32">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="7">7 days</SelectItem>
              <SelectItem value="14">14 days</SelectItem>
              <SelectItem value="30">30 days</SelectItem>
              <SelectItem value="90">90 days</SelectItem>
              <SelectItem value="365">1 year</SelectItem>
            </SelectContent>
          </Select>
          <Button variant="outline" size="sm" onClick={handleExport}>
            <Download className="mr-2 h-4 w-4" />
            Export CSV
          </Button>
        </div>
      </div>

      {/* Top row: overview numbers */}
      <div className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Acceptance Rate</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="text-center">
              <p className="text-4xl font-bold">
                {summary.total_done > 0
                  ? `${summary.acceptance_rate.toFixed(1)}%`
                  : "N/A"}
              </p>
              <p className="mt-1 text-sm text-muted-foreground">
                First-attempt success ({summary.first_attempt_done}/{summary.total_done})
              </p>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Total Spend</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="text-center">
              <p className="text-4xl font-bold">${summary.overview.total_cost.toFixed(2)}</p>
              <CostSplitText split={summary.overview.total_cost_split} className="block text-sm" />
              <p className="mt-1 text-sm text-muted-foreground">
                ${summary.overview.weekly_cost.toFixed(2)} this week
              </p>
              <CostSplitText split={summary.overview.weekly_cost_split} className="block" />
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Tickets</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="text-center">
              <p className="text-4xl font-bold">{summary.overview.tickets_done}</p>
              <p className="mt-1 text-sm text-muted-foreground">
                completed of {summary.overview.tickets_total} total
                {summary.overview.tickets_cancelled > 0 && `, ${summary.overview.tickets_cancelled} cancelled`}
              </p>
            </div>
          </CardContent>
        </Card>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {/* Ticket Velocity */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Ticket Velocity</CardTitle>
          </CardHeader>
          <CardContent>
            {!summary.velocity?.length ? (
              <p className="text-sm text-muted-foreground">No completed tickets in this period.</p>
            ) : (
              <div className="space-y-1">
                {summary.velocity.map((pt) => (
                  <div key={pt.date} className="flex items-center justify-between text-sm">
                    <span className="text-muted-foreground">{pt.date}</span>
                    <div className="flex items-center gap-2">
                      <div
                        className="h-2 rounded bg-primary"
                        style={{ width: `${Math.min(pt.count * 20, 120)}px` }}
                      />
                      <span className="w-6 text-right font-mono">{pt.count}</span>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        {/* Cost by Type */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Cost by Type</CardTitle>
          </CardHeader>
          <CardContent>
            {!summary.cost_by_type?.length ? (
              <p className="text-sm text-muted-foreground">No cost data.</p>
            ) : (
              <div className="space-y-2">
                {summary.cost_by_type.map((item) => {
                  const total = summary.cost_by_type!.reduce((s, v) => s + v.dollars, 0);
                  return (
                    <div key={item.label}>
                      <div className="flex items-center justify-between text-sm">
                        <span className="capitalize">{item.label} ({item.count})</span>
                        <span className="font-mono">${item.dollars.toFixed(2)}</span>
                      </div>
                      <CostSplitBar
                        dollars={item.dollars}
                        measured={item.measured_dollars}
                        estimated={item.estimated_dollars}
                        of={total}
                        color="bg-chart-1"
                      />
                      {item.dollars > 0 && <CostSplitText split={rowSplit(item)} />}
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>

        {/* Cost by Agent */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Cost by Agent</CardTitle>
          </CardHeader>
          <CardContent>
            {!summary.cost_by_agent?.length ? (
              <p className="text-sm text-muted-foreground">No agent cost data.</p>
            ) : (
              <div className="space-y-2">
                {summary.cost_by_agent.map((item) => {
                  const total = summary.cost_by_agent!.reduce((s, v) => s + v.dollars, 0);
                  return (
                    <div key={item.label}>
                      <div className="flex items-center justify-between text-sm">
                        <span className="font-mono">{item.label} ({item.count})</span>
                        <span className="font-mono">${item.dollars.toFixed(2)}</span>
                      </div>
                      <CostSplitBar
                        dollars={item.dollars}
                        measured={item.measured_dollars}
                        estimated={item.estimated_dollars}
                        of={total}
                        color="bg-chart-2"
                      />
                      {item.dollars > 0 && <CostSplitText split={rowSplit(item)} />}
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        {/* Agent Performance */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Agent Performance</CardTitle>
          </CardHeader>
          <CardContent>
            {!summary.agents?.length ? (
              <p className="text-sm text-muted-foreground">No agent data.</p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b text-left text-muted-foreground">
                      <th className="pb-2">Agent</th>
                      <th className="pb-2 text-right">Done</th>
                      <th className="pb-2 text-right">Total</th>
                      <th className="pb-2 text-right">Rate</th>
                      <th className="pb-2 text-right">Avg Cost</th>
                      <th className="pb-2 text-right">Total Cost</th>
                    </tr>
                  </thead>
                  <tbody>
                    {summary.agents.map((a) => (
                      <tr key={a.agent} className="border-b last:border-0">
                        <td className="py-2 font-mono">{a.agent}</td>
                        <td className="py-2 text-right">{a.done}</td>
                        <td className="py-2 text-right">{a.total}</td>
                        <td className="py-2 text-right">{a.success_rate.toFixed(0)}%</td>
                        <td className="py-2 text-right font-mono">${a.avg_cost.toFixed(2)}</td>
                        <td className="py-2 text-right font-mono">
                          ${a.total_cost.toFixed(2)}
                          {a.total_cost > 0 && <CostSplitText split={a.total_cost_split} className="block font-sans" />}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>

        {/* Spec Progress */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Spec Progress</CardTitle>
          </CardHeader>
          <CardContent>
            {!summary.spec_progress?.length ? (
              <p className="text-sm text-muted-foreground">No active specs.</p>
            ) : (
              <div className="space-y-3">
                {summary.spec_progress.map((sp) => (
                  <div key={sp.spec_id}>
                    <div className="flex items-center justify-between text-sm">
                      <span className="truncate">{sp.title}</span>
                      <span className="shrink-0 text-muted-foreground">
                        {sp.done}/{sp.total} ({sp.progress.toFixed(0)}%)
                      </span>
                    </div>
                    <div className="mt-1 h-2 w-full rounded bg-muted">
                      <div
                        className="h-2 rounded bg-status-success"
                        style={{ width: `${sp.progress}%` }}
                      />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
