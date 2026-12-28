import { requestJson } from "@/lib/api"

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

const PATH = "/api/v1/print-server"

export function fetchPrintServer(signal?: AbortSignal): Promise<PrintServer> {
  return requestJson(PATH, { signal })
}

/** Saves the address without contacting the server, which may be off. */
export function savePrintServer(url: string): Promise<PrintServer> {
  return requestJson(PATH, { method: "PUT", body: { url } })
}

/** Tries an address without saving it. */
export function testPrintServer(
  url: string,
  signal: AbortSignal
): Promise<ServerAnswer> {
  return requestJson(`${PATH}/test`, { method: "POST", body: { url }, signal })
}

export function fetchQueues(signal?: AbortSignal): Promise<ServerAnswer> {
  return requestJson(`${PATH}/queues`, { signal })
}
