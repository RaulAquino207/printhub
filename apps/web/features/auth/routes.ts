import type { Session } from "@/features/auth/session"

export const SIGN_IN_PATH = "/entrar"
export const FIRST_ACCESS_PATH = "/primeiro-acesso"

/** What is known about the visitor. "setup" means there is no account yet. */
export type SessionStatus = Session["status"]

/**
 * Where to go after signing in. Only same-app paths are accepted, so a link
 * like /entrar?next=https://evil.example cannot redirect elsewhere.
 */
function safeNext(next: string | null) {
  if (!next?.startsWith("/") || next.startsWith("//")) return "/"
  return next.startsWith(SIGN_IN_PATH) ? "/" : next // never back to signing in
}

/**
 * Where the app sends a visitor who cannot use this page; null when they can.
 * search is the query string, which says where to go after signing in.
 */
export function redirectFor(
  status: SessionStatus,
  pathname: string,
  search = ""
) {
  const onFirstAccess = pathname === FIRST_ACCESS_PATH

  switch (status) {
    case "setup":
      return onFirstAccess ? null : FIRST_ACCESS_PATH
    case "anonymous":
      if (pathname === SIGN_IN_PATH) return null
      return onFirstAccess
        ? SIGN_IN_PATH
        : `${SIGN_IN_PATH}?next=${encodeURIComponent(pathname)}`
    case "authenticated":
      if (pathname === SIGN_IN_PATH)
        return safeNext(new URLSearchParams(search).get("next"))
      return onFirstAccess ? "/" : null
    default:
      return null
  }
}
