"use client"

import { useCallback, useEffect, useRef, useState, type RefObject } from "react"

export type Loaded<T> =
  | { status: "loading" }
  | { status: "error" }
  /** `stale`: the last refresh failed, and `data` is from before it. */
  | { status: "success"; data: T; stale: boolean }

/**
 * Loads data from the API when the component mounts. `load` must be a stable
 * function. A new load cancels the one in progress.
 */
export function useLoad<T>(load: (signal: AbortSignal) => Promise<T>) {
  const [state, setState] = useState<Loaded<T>>({ status: "loading" })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()

    load(controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        setState({ status: "success", data, stale: false })
      })
      .catch(() => {
        if (controller.signal.aborted) return
        setState((prev) =>
          prev.status === "success"
            ? { ...prev, stale: true }
            : { status: "error" }
        )
      })

    return () => controller.abort()
  }, [load, attempt])

  /** Loads again and keeps showing the current data until then. */
  const refresh = useCallback(() => setAttempt((n) => n + 1), [])

  /** Loads again from scratch, after an error. */
  const retry = useCallback(() => {
    setState({ status: "loading" })
    refresh()
  }, [refresh])

  /** Changes the data with what the API answered to another request. */
  const update = useCallback(
    (change: (data: T) => T) =>
      setState((prev) =>
        prev.status === "success" ? { ...prev, data: change(prev.data) } : prev
      ),
    []
  )

  return { ...state, refresh, retry, update }
}

export type Load<T> = ReturnType<typeof useLoad<T>>

/**
 * A `retry` for a button that disappears while loading: the focus goes to the
 * result, or to the new error.
 */
export function useRetryWithFocus(
  { status, retry }: Pick<Load<unknown>, "status" | "retry">,
  result: RefObject<HTMLElement | null>,
  error: RefObject<HTMLElement | null>
) {
  const retrying = useRef(false)

  useEffect(() => {
    if (!retrying.current || status === "loading") return
    retrying.current = false
    const target = status === "error" ? error : result
    target.current?.focus()
  }, [status, result, error])

  return () => {
    retrying.current = true
    retry()
  }
}
