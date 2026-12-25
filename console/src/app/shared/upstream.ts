// An upstream as two of them are compared (the server's
// store.NormalizeUpstream): no space around, no trailing slash, the scheme
// and host in lower case. The same service written two ways is the same
// application - which is what an OIDC client is attached to.
export function normalUpstream(raw: string | undefined): string {
  const v = (raw ?? '').trim().replace(/\/+$/, '');
  try {
    const u = new URL(v);
    if (!u.host) return v;
    return `${u.protocol}//${u.host}${u.pathname.replace(/\/+$/, '')}${u.search}`;
  } catch {
    return v;
  }
}
