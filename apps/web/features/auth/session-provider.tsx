"use client"

import {
  createContext,
  use,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react"
import { usePathname, useRouter } from "next/navigation"
import { CircleAlert } from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { UNAUTHENTICATED_EVENT } from "@/lib/api"
import { logout, type User } from "@/features/auth/auth"
import { redirectFor } from "@/features/auth/routes"
import { checkSession, type Session } from "@/features/auth/session"

type SessionContextValue = Session & {
  signIn: (user: User) => void
  signOut: () => Promise<void>
  /** Checks the session again, e.g. after the API was unreachable. */
  retry: () => void
}

const SessionContext = createContext<SessionContextValue | null>(null)

export function useSession() {
  const ctx = use(SessionContext)
  if (!ctx) throw new Error("useSession must be used inside SessionProvider")
  return ctx
}

/**
 * Knows who is signed in and keeps everyone else on the sign-in page, or on the
 * first access page while there is no account. The session cookie is HttpOnly
 * and belongs to the API's host, so the web asks the API (GET /auth/me) instead
 * of reading it.
 *
 * This guard is for navigation only; the API enforces access on every request.
 */
export function SessionProvider({ children }: { children: React.ReactNode }) {
  const pathname = usePathname()
  const router = useRouter()
  const [session, setSession] = useState<Session>({ status: "loading" })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let active = true
    checkSession().then((session) => active && setSession(session))
    return () => {
      active = false
    }
  }, [attempt])

  useEffect(() => {
    const { search } = window.location
    const redirect = redirectFor(session.status, pathname, search)
    if (redirect) router.replace(redirect)
  }, [session.status, pathname, router])

  const signIn = useCallback(
    (user: User) => setSession({ status: "authenticated", user }),
    []
  )
  const signOut = useCallback(async () => {
    await logout()
    setSession({ status: "anonymous" })
  }, [])
  const retry = useCallback(() => {
    setSession({ status: "loading" })
    setAttempt((n) => n + 1)
  }, [])

  // Any API call answering 401 (e.g. an expired session) checks again: the
  // account may have been reset too.
  useEffect(() => {
    window.addEventListener(UNAUTHENTICATED_EVENT, retry)
    return () => window.removeEventListener(UNAUTHENTICATED_EVENT, retry)
  }, [retry])

  return (
    <SessionContext value={{ ...session, signIn, signOut, retry }}>
      {children}
    </SessionContext>
  )
}

/**
 * Shows a page only to those who can use it; otherwise a connection error or a
 * placeholder, while the session is checked or the visitor is redirected.
 */
export function SessionGate({ children }: { children: React.ReactNode }) {
  const session = useSession()
  const redirect = redirectFor(session.status, usePathname())

  if (session.status === "error") return <SessionError />
  if (session.status === "loading" || redirect) {
    return (
      <div aria-busy aria-label="Carregando" className="flex flex-col gap-3">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-4 w-96 max-w-full" />
      </div>
    )
  }
  return children
}

/** Takes the focus, so the keyboard and screen readers start at the problem. */
function SessionError() {
  const session = useSession()
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => ref.current?.focus(), [])

  return (
    <Alert ref={ref} tabIndex={-1} variant="destructive" className="max-w-2xl">
      <CircleAlert aria-hidden />
      <AlertTitle>Não foi possível verificar a sessão.</AlertTitle>
      <AlertDescription>
        <p>Verifique se a API está em execução e tente novamente.</p>
        <Button
          variant="outline"
          size="sm"
          className="text-foreground"
          onClick={session.retry}
        >
          Tentar novamente
        </Button>
      </AlertDescription>
    </Alert>
  )
}
