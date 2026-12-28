import { ApiError } from "@/lib/api"
import { fetchFirstAccessOpen, fetchMe, type User } from "@/features/auth/auth"

export type Session =
  | { status: "loading" }
  | { status: "authenticated"; user: User }
  | { status: "setup" } // there is no account yet
  | { status: "anonymous" }
  | { status: "error" } // the API could not be reached

/** Asks the API who the visitor is. */
export async function checkSession(): Promise<Session> {
  try {
    return { status: "authenticated", user: await fetchMe() }
  } catch (err) {
    if (!(err instanceof ApiError && err.status === 401)) {
      return { status: "error" }
    }
  }
  try {
    return { status: (await fetchFirstAccessOpen()) ? "setup" : "anonymous" }
  } catch {
    return { status: "error" }
  }
}
