import { useEffect } from "react";
import { useParams } from "react-router-dom";
import { useProject } from "@/hooks/use-projects";
import { ApiError } from "@/lib/api";

/**
 * Names the browser's tab, its history entry and a bookmark after the page:
 * "HDN-12 A title · Project · Hadron". Every page calls it once, above any
 * return, so that a page still loading or not found has a title too.
 */
export function usePageTitle(page: string) {
  const { slug = "" } = useParams<{ slug: string }>();
  // Whatever else needs the project keeps it fresh: a title is no reason to ask again.
  const { data: project, error } = useProject(slug, Infinity);
  const missing = error instanceof ApiError && error.status === 404;
  const title = [missing ? "Project not found" : page, !missing && (project?.name ?? slug), "Hadron"]
    .filter(Boolean)
    .join(" · ");
  useEffect(() => {
    document.title = title;
  }, [title]);
}
