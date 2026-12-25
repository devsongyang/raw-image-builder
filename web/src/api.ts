import type { Params, Profile, RunState } from "./types";

async function json<T>(res: Response): Promise<T> {
  if (!res.ok) {
    const text = await res.text();
    throw new Error(text || res.statusText);
  }
  return res.json() as Promise<T>;
}

export async function fetchProfiles(): Promise<Profile[]> {
  return json(await fetch("/api/profiles"));
}

export async function fetchDefaults(profileId: string): Promise<Params> {
  return json(await fetch(`/api/defaults?profile=${encodeURIComponent(profileId)}`));
}

export async function fetchHealth(): Promise<{ ok: boolean; dryRunDefault: boolean }> {
  return json(await fetch("/api/health"));
}

export async function listRuns(): Promise<RunState[]> {
  return json(await fetch("/api/runs"));
}

export async function createRun(params: Params): Promise<RunState> {
  return json(
    await fetch("/api/runs", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(params),
    })
  );
}

export async function getRun(id: string): Promise<RunState> {
  return json(await fetch(`/api/runs/${id}`));
}

export async function postAction(id: string, action: "start" | "next" | "retry" | "cancel"): Promise<void> {
  const res = await fetch(`/api/runs/${id}/${action}`, { method: "POST" });
  if (!res.ok) {
    throw new Error(await res.text());
  }
}

export async function fetchLog(id: string, step: number): Promise<string> {
  const res = await fetch(`/api/runs/${id}/logs/${step}`);
  if (!res.ok) {
    return "";
  }
  return res.text();
}

export function screenshotURL(id: string, path: string): string {
  const name = path.split("/").pop() || path;
  return `/api/runs/${id}/screenshots/${name}`;
}
