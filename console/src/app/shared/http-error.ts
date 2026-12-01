// What the gateway said when it refused a request: its JSON body carries the
// reason in `error`, a sentence written for the operator. Anything else (a
// network failure, a proxy's HTML page, a body that is not ours) falls back to
// the caller's own words, never to a technical dump.
export function errorText(e: unknown, fallback?: string): string {
  let body = (e as { error?: unknown } | null | undefined)?.error;
  // A request made for text (a download) gets its refusal as the raw JSON.
  if (typeof body === 'string') {
    try {
      body = JSON.parse(body);
    } catch {
      body = undefined;
    }
  }
  const said = (body as { error?: unknown } | null | undefined)?.error;
  if (typeof said === 'string' && said) return said;
  return fallback ?? $localize`:@@Request_failed:Request failed`;
}

// A 403 on a list a screen only borrows (the routes for a filter, the users
// for a name) is the reader's perimeter, not a failure: the list is empty for
// them, and a "could not read" line would report a rule as a fault.
export function isRefusal(e: unknown): boolean {
  return (e as { status?: number } | null | undefined)?.status === 403;
}
