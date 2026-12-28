export const SIGN_IN_PATH = "/entrar"
export const FIRST_ACCESS_PATH = "/primeiro-acesso"

/** What is known about the visitor. "setup" means there is no account yet. */
export type SessionStatus =
  "loading" | "setup" | "anonymous" | "authenticated" | "error"

/** Where the app sends a visitor who cannot use this page; null when they can. */
export function redirectFor(status: SessionStatus, pathname: string) {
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
      // The sign-in form leaves its own page: it knows where to go next.
      return onFirstAccess ? "/" : null
    default:
      return null
  }
}
