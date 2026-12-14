export type User = { id: number; name: string; email: string; role: "admin" | "member"; kindle: string };

export type Book = {
  id: number; title: string; author: string; series: string; seriesIndex: number; language: string;
  description: string; format: string; size: number; color: string; hasCover: boolean;
  addedAt: number; read: boolean; lastSentAt: number;
};

export type Status = { setupNeeded: boolean; user: User | null; formats: string[]; folderImport: boolean; aiEnabled: boolean };

export const SIGNED_OUT = "bookery:signed-out";

/** Calls the server. Plain objects are sent as JSON; errors carry the server's message. */
export async function api<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  const raw = body instanceof FormData || body instanceof Blob;
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers: body && !raw ? { "Content-Type": "application/json" } : undefined,
      body: body === undefined ? undefined : raw ? (body as BodyInit) : JSON.stringify(body),
    });
  } catch {
    throw new Error("Can't reach the Bookery server.");
  }
  const data = res.status === 204 ? undefined : await res.json().catch(() => undefined);
  if (!res.ok) {
    if (res.status === 401 && path !== "/login") dispatchEvent(new Event(SIGNED_OUT));
    throw new Error(data?.error ?? `The server answered ${res.status}.`);
  }
  return data as T;
}

export const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** Turns a submitted form into an object of strings. */
export const fields = (form: HTMLFormElement) =>
  Object.fromEntries([...new FormData(form)].map(([k, v]) => [k, String(v)]));
