import { ApiError, requestJson } from "@/lib/api"
import { arrayOf, isBoolean, isString, nullable, shape } from "@/lib/shape"

// Mirrors the API contract of /api/v1/print-server.

export type PrintServer = {
  /** "" while it is not configured. */
  url: string
  simulated: boolean
}

export type Queue = {
  name: string
  description: string
  model: string
  linkedPrinterId: string | null
  linkedPrinterName: string | null
}

/** What the server answered: nothing usable, or its queues, maybe none. */
export type ServerAnswer = {
  reachable: boolean
  simulated: boolean
  queues: Queue[]
}

const isPrintServer = shape<PrintServer>({
  url: isString,
  simulated: isBoolean,
})

const isServerAnswer = shape<ServerAnswer>({
  reachable: isBoolean,
  simulated: isBoolean,
  queues: arrayOf(
    shape<Queue>({
      name: isString,
      description: isString,
      model: isString,
      linkedPrinterId: nullable(isString),
      linkedPrinterName: nullable(isString),
    })
  ),
})

const PATH = "/api/v1/print-server"

export function fetchPrintServer(signal?: AbortSignal): Promise<PrintServer> {
  return requestJson(PATH, isPrintServer, { signal })
}

/**
 * Saves the address without contacting the server, which may be off. When the
 * answer does not say whether it was saved, the address saved now does.
 */
export async function savePrintServer(url: string): Promise<PrintServer> {
  try {
    return await requestJson(PATH, isPrintServer, {
      method: "PUT",
      body: { url },
    })
  } catch (err) {
    const refused =
      err instanceof ApiError && err.status >= 400 && err.status < 500
    const current = refused ? null : await fetchPrintServer().catch(() => null)
    // "" means that no address was ever saved.
    if (current?.url && current.url === asSaved(url)) return current
    throw err
  }
}

/**
 * The form the API saves an address in: without the final slash, and each
 * character in lower case by itself. toLowerCase on the whole text differs:
 * it turns "İ" into two characters, and "Σ" depends on its neighbors.
 */
function asSaved(url: string) {
  return Array.from(
    url.replace(/\/$/, ""),
    (char) => Array.from(char.toLowerCase())[0]
  ).join("")
}

/** Tries an address without saving it. */
export function testPrintServer(
  url: string,
  signal: AbortSignal
): Promise<ServerAnswer> {
  return requestJson(`${PATH}/test`, isServerAnswer, {
    method: "POST",
    body: { url },
    signal,
  })
}

export function fetchQueues(signal?: AbortSignal): Promise<ServerAnswer> {
  return requestJson(`${PATH}/queues`, isServerAnswer, { signal })
}
