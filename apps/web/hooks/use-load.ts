"use client"

import { useCallback, useEffect, useRef, useState, type RefObject } from "react"

export type Loaded<T> =
  /** `data` is from before a retry, when there is any. */
  | { status: "loading"; data?: T }
  | { status: "error" }
  /** `stale`: the last load failed, and `data` is from before it. */
  | { status: "success"; data: T; stale: boolean }

export function hasFailed(state: Loaded<unknown>) {
  return state.status === "error" || (state.status === "success" && state.stale)
}

/** What was loaded or confirmed so far; a failure never throws it away. */
export function knownData<T>(state: Loaded<T>): T | undefined {
  return state.status === "error" ? undefined : state.data
}

export function afterFailure<T>(state: Loaded<T>): Loaded<T> {
  const data = knownData(state)
  return data === undefined
    ? { status: "error" }
    : { status: "success", data, stale: true }
}

export function afterChange<T>(
  state: Loaded<T>,
  change: (data: T | undefined) => T | undefined
): Loaded<T> {
  const data = change(knownData(state))
  return data === undefined
    ? state
    : { status: "success", data, stale: hasFailed(state) }
}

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
        setState(afterFailure)
      })

    return () => controller.abort()
  }, [load, attempt])

  /** Loads again and keeps showing the current data until then. */
  const refresh = useCallback(() => setAttempt((n) => n + 1), [])

  /** Loads again after a failure, and shows it. */
  const retry = useCallback(() => {
    setState((prev) => ({ status: "loading", data: knownData(prev) }))
    refresh()
  }, [refresh])

  /**
   * Changes the data with what the API answered to another request. `change`
   * gets undefined when nothing was loaded, and returns it to change nothing.
   */
  const update = useCallback(
    (change: (data: T | undefined) => T | undefined) =>
      setState((prev) => afterChange(prev, change)),
    []
  )

  return { ...state, refresh, retry, update }
}

export type Load<T> = ReturnType<typeof useLoad<T>>

/**
 * A `retry` for a button that disappears while loading: the focus goes to the
 * result, or to the error when it `failed` again.
 */
export function useRetryWithFocus(
  { status, retry }: Pick<Load<unknown>, "status" | "retry">,
  failed: boolean,
  result: RefObject<HTMLElement | null>,
  error: RefObject<HTMLElement | null>
) {
  const retrying = useRef(false)

  useEffect(() => {
    if (!retrying.current || status === "loading") return
    retrying.current = false
    const target = failed ? error : result
    target.current?.focus()
  }, [status, failed, result, error])

  return () => {
    retrying.current = true
    retry()
  }
}
