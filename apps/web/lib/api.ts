import type { Check } from "@/lib/shape"

/**
 * Base URL of the PrintHub API. The web and the API are separate origins
 * (ADR 0003), so the browser calls the API cross-origin.
 *
 * NEXT_PUBLIC_ variables are inlined at build time.
 */
export const API_URL =
  process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080"

/**
 * Header the API requires on state-changing requests (CSRF protection, ADR
 * 0003). A custom header forces a CORS preflight, which other sites fail.
 */
export const CSRF_HEADER = { "X-Requested-With": "PrintHub" }

/** Fired on window when the API answers 401: the session is gone. */
export const UNAUTHENTICATED_EVENT = "printhub:unauthenticated"

export function notifyUnauthenticated() {
  window.dispatchEvent(new Event(UNAUTHENTICATED_EVENT))
}

/**
 * fetch against the API. Always sends the session cookie
 * (`credentials: "include"`), adds the CSRF header to anything but GET, and
 * announces a 401 so the app can return to the sign-in page.
 */
export async function apiFetch(path: string, init: RequestInit = {}) {
  const method = (init.method ?? "GET").toUpperCase()
  const headers = new Headers(init.headers)
  if (method !== "GET" && method !== "HEAD") {
    for (const [name, value] of Object.entries(CSRF_HEADER)) {
      headers.set(name, value)
    }
  }

  const res = await fetch(`${API_URL}${path}`, {
    ...init,
    headers,
    credentials: "include",
  })
  if (res.status === 401 && !path.startsWith("/api/v1/auth/")) {
    notifyUnauthenticated()
  }
  return res
}

/** After this, a silent API is an error the visitor can act on. */
const TIMEOUT_MS = 10_000
/** A form carries a file, and the connection may be slow. */
const UPLOAD_TIMEOUT_MS = 60_000

/**
 * Sends JSON, or a form as it is, and receives JSON; throws ApiError when the
 * API refuses, or when its answer is not what `isExpected` describes.
 */
export async function requestJson<T>(
  path: string,
  isExpected: Check<T>,
  {
    method,
    body,
    signal,
  }: { method?: string; body?: unknown; signal?: AbortSignal } = {}
): Promise<T> {
  const isForm = body instanceof FormData
  const isJson = body !== undefined && !isForm
  const timeout = AbortSignal.timeout(isForm ? UPLOAD_TIMEOUT_MS : TIMEOUT_MS)
  const res = await apiFetch(path, {
    method,
    // The browser sets the type of a form itself, with its boundary.
    headers: isJson ? { "Content-Type": "application/json" } : {},
    body: isJson ? JSON.stringify(body) : body,
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
  })
  if (!res.ok) throw await toApiError(res)
  // 204 has no body.
  const answer: unknown = res.status === 204 ? undefined : await res.json()
  if (!isExpected(answer)) throw new ApiError(res.status, "unexpected_answer")
  return answer
}

export type FieldError = { field: string; reason: string }

/** An error answered by the API, or a network failure (status 0). */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly fields: FieldError[] = [],
    /** Seconds to wait before trying again, when the API says so. */
    readonly retryAfter?: number
  ) {
    super(`API error ${status}: ${code}`)
  }
}

export async function toApiError(res: Response): Promise<ApiError> {
  const retryAfter = Number(res.headers.get("Retry-After")) || undefined
  try {
    const { error } = await res.json()
    return new ApiError(res.status, error.code, error.fields, retryAfter)
  } catch {
    return new ApiError(res.status, "unknown_error")
  }
}
