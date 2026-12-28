import { apiFetch, toApiError } from "@/lib/api"

export type User = { username: string }

/** After this, a silent API is an error the visitor can act on. */
const TIMEOUT_MS = 10_000

/** The signed-in user; throws ApiError(401) without a valid session. */
export async function fetchMe(): Promise<User> {
  const res = await apiFetch("/api/v1/auth/me", {
    signal: AbortSignal.timeout(TIMEOUT_MS),
  })
  if (!res.ok) throw await toApiError(res)
  return (await res.json()).user
}

/** Whether there is no account yet, so the first one can be created. */
export async function fetchFirstAccessOpen(): Promise<boolean> {
  const res = await apiFetch("/api/v1/auth/setup", {
    signal: AbortSignal.timeout(TIMEOUT_MS),
  })
  if (!res.ok) throw await toApiError(res)
  return (await res.json()).open
}

/** Creates the only account and signs it in. */
export async function createFirstAccount({
  code,
  username,
  password,
}: {
  code: string
  username: string
  password: string
}): Promise<User> {
  const res = await apiFetch("/api/v1/auth/setup", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code, username, password }),
    signal: AbortSignal.timeout(TIMEOUT_MS),
  })
  if (!res.ok) throw await toApiError(res)
  return (await res.json()).user
}

export async function login(username: string, password: string): Promise<User> {
  const res = await apiFetch("/api/v1/auth/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username, password }),
  })
  if (!res.ok) throw await toApiError(res)
  return (await res.json()).user
}

export async function logout() {
  const res = await apiFetch("/api/v1/auth/logout", { method: "POST" })
  if (!res.ok && res.status !== 401) throw await toApiError(res)
}
