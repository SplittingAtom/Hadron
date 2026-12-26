import { useEffect, useState } from "react";
import { Moon, Sparkles, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { applyTheme, NEXT_LABEL, nextTheme, readTheme, type Theme } from "@/lib/theme";

const ICON: Record<Theme, typeof Sun> = { light: Sun, dark: Moon, "tokyo-night": Sparkles };

/** Cycles Light, Dark, Tokyo Night. The icon shows the current theme. */
export function ThemeToggle() {
  const [theme, setTheme] = useState<Theme>(readTheme);

  useEffect(() => {
    applyTheme(theme);
  }, [theme]);

  const Icon = ICON[theme];
  return (
    <Button
      variant="ghost"
      size="sm"
      className="h-8 w-8 p-0"
      onClick={() => setTheme(nextTheme(theme))}
      title={NEXT_LABEL[theme]}
      aria-label={NEXT_LABEL[theme]}
    >
      <Icon className="h-4 w-4" />
    </Button>
  );
}
