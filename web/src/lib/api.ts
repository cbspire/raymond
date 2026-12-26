const sessionKey = "raymond-session";

// A tab-scoped capability is sent only in explicit management requests. It is
// never an HTTP cookie, query parameter, or persistent localStorage value.
export function sessionHeaders(): Record<string, string> {
  const token = sessionStorage.getItem(sessionKey);
  return token ? { "X-Raymond-Session": token } : {};
}

export function hasSession(): boolean {
  return sessionStorage.getItem(sessionKey) !== null;
}

export function rememberSession(token: string) {
  sessionStorage.setItem(sessionKey, token);
}

export function forgetSession() {
  sessionStorage.removeItem(sessionKey);
}

export async function api<T>(
  path: string,
  body?: unknown,
  csrf = "",
  signal?: AbortSignal,
  method = body ? "POST" : "GET",
): Promise<T> {
  const response = await fetch("/api/v1/" + path, {
    method,
    credentials: "omit",
    redirect: "error",
    cache: "no-store",
    headers: {
      ...sessionHeaders(),
      ...(body ? { "Content-Type": "application/json" } : {}),
      ...(method !== "GET" ? { "X-Raymond-CSRF": csrf } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
    signal,
  });
  const data = await response.json();
  if (!response.ok)
    throw new Error(data.error || "Raymond could not complete this request.");
  return data;
}
