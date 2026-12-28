import { afterEach, describe, expect, it, vi } from "vitest"

import {
  fetchPrintServer,
  fetchQueues,
  savePrintServer,
} from "@/features/printers/print-server"
import {
  createPrinter,
  deletePrinter,
  fetchPrinters,
  withRefusedPrinter,
  type Printer,
} from "@/features/printers/printers"

afterEach(() => vi.restoreAllMocks())

const lost = new TypeError("Failed to fetch")
const json = (body: unknown, status = 200) => Response.json(body, { status })

/** Answers the requests in order; an Error is a failed one. */
function mockApi(...answers: (Response | Error)[]) {
  const fetch = vi.spyOn(globalThis, "fetch")
  for (const answer of answers) {
    if (answer instanceof Error) fetch.mockRejectedValueOnce(answer)
    else fetch.mockResolvedValueOnce(answer)
  }
  return fetch
}

const printer = {
  id: "1",
  name: "HP",
  model: "",
  queueName: null,
  status: "unlinked",
  simulated: false,
  capabilities: {
    colorModes: [],
    paperSizes: [],
    orientations: [],
    duplex: false,
    pageRanges: false,
    maxCopies: 0,
  },
}
const queue = {
  name: "hp",
  description: "",
  model: "",
  linkedPrinterId: null,
  linkedPrinterName: null,
}
const answer = { reachable: true, simulated: false, queues: [queue] }

describe("an answer of the API", () => {
  it("is accepted with fields this version does not know", async () => {
    mockApi(json({ printers: [{ ...printer, added: 1 }], added: 1 }))
    expect(await fetchPrinters()).toHaveLength(1)
    mockApi(json(answer))
    expect(await fetchQueues()).toEqual(answer)
    mockApi(json(printer, 201))
    expect(await createPrinter(printer)).toEqual(printer)
    mockApi(new Response(null, { status: 204 }))
    expect(await deletePrinter("1")).toBeUndefined()
  })

  it.each([
    [fetchPrinters, null],
    [fetchPrinters, { items: [] }],
    [fetchPrinters, { printers: [null] }],
    [fetchPrinters, { printers: [{ ...printer, queueName: undefined }] }],
    [fetchPrinters, { printers: [{ ...printer, status: "new" }] }],
    [fetchPrinters, { printers: [{ ...printer, capabilities: {} }] }],
    [() => createPrinter(printer), { printer }],
    [fetchPrintServer, { url: null, simulated: false }],
    [fetchQueues, { ...answer, queues: null }],
    [fetchQueues, { ...answer, queues: [{ ...queue, name: 1 }] }],
  ])("is an error when it is not as expected (%#)", async (request, body) => {
    mockApi(json(body))
    await expect(request()).rejects.toMatchObject({ code: "unexpected_answer" })
  })
})

it("does not offer a refused printer, and only that one", () => {
  const online = { ...printer, status: "online" } as Printer
  const other = { ...online, id: "2" }
  expect(withRefusedPrinter([online, other], "1")).toEqual([
    { ...online, status: "offline" },
    other,
  ])
})

describe("savePrintServer", () => {
  const saved = { url: "http://pi:631", simulated: false }
  const old = { url: "http://old:631", simulated: false }

  it.each([
    ["is lost", lost],
    ["is a server error", json({}, 500)],
    ["is not as expected", json({})],
  ])("checks the saved address when the answer %s", async (_, answer) => {
    mockApi(answer, json(saved))
    expect(await savePrintServer("http://PI:631/")).toEqual(saved)
  })

  // The second address of each is what the API saves for the first.
  it.each([
    ["http://İ.lab.example:631/", "http://i.lab.example:631"],
    ["http://ΟΔΟΣ:631", "http://οδοσ:631"],
  ])("knows %s in the form the API saves", async (typed, url) => {
    mockApi(lost, json({ url, simulated: false }))
    expect(await savePrintServer(typed)).toMatchObject({ url })
  })

  it.each(["", "/"])("does not take no address for %j", async (typed) => {
    mockApi(lost, json({ url: "", simulated: false }))
    await expect(savePrintServer(typed)).rejects.toBe(lost)
  })

  it.each([
    ["is another one", json(old)],
    ["is unknown too", new Error("lost too")],
  ])("fails when the saved address %s", async (_, current) => {
    mockApi(lost, current)
    await expect(savePrintServer(saved.url)).rejects.toBe(lost)
  })

  it("believes a refusal", async () => {
    const fetch = mockApi(json({ error: { code: "active_jobs_exist" } }, 409))
    await expect(savePrintServer(saved.url)).rejects.toMatchObject({
      code: "active_jobs_exist",
    })
    expect(fetch).toHaveBeenCalledTimes(1)
  })
})
