import type { Session } from "@/features/auth/session"

export const SIGN_IN_PATH = "/entrar"
export const FIRST_ACCESS_PATH = "/primeiro-acesso"

/** What is known about the visitor. "setup" means there is no account yet. */
export type SessionStatus = Session["status"]

// Only a base to resolve paths against; the app never goes there.
const APP_ORIGIN = "http://app.invalid"

/**
 * Where to go after signing in: a page of this app other than the sign-in page,
 * or the home page. It judges the address the browser would open, not the text
 * of the link: "/fila/../entrar" is the sign-in page.
 */
function safeNext(next: string | null) {
  try {
    const { origin, pathname, search, hash } = new URL(next ?? "/", APP_ORIGIN)
    const page = decodeURIComponent(pathname)
    const leavesApp = origin !== APP_ORIGIN || page.startsWith("//")
    if (leavesApp || page.startsWith(SIGN_IN_PATH)) return "/"
    return pathname + search + hash
  } catch {
    return "/" // not an address
  }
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
