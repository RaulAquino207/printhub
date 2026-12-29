import { describe, expect, it } from "vitest"

import type { Queue } from "@/features/printers/print-server"
import {
  NO_QUEUE,
  queueChoice,
  queueKey,
  queueList,
  sameQueue,
  type QueueList,
  type RefusedQueue,
} from "@/features/printers/queue-choice"

function queue(name: string, linkedPrinterId: string | null = null): Queue {
  return {
    name,
    description: "",
    model: `Model of ${name}`,
    linkedPrinterId,
    linkedPrinterName: linkedPrinterId && `Printer ${linkedPrinterId}`,
  }
}

function list(load: number, ...queues: Queue[]): QueueList {
  return queueList({ reachable: true, simulated: false, queues }, load)
}

function unreachable(load: number, before?: QueueList): QueueList {
  const answer = { reachable: false, simulated: false, queues: [] }
  return queueList(answer, load, before)
}

const registering = { selected: NO_QUEUE, refused: [], saving: false }
const names = (queues: Queue[]) => queues.map((q) => q.name)

it.each([
  ["b", "B", true],
  ["Área", "ÁREA", true],
  ["Área", "área", false],
  ["b", "a", false],
])("knows if %s and %s are one queue", (a, b, same) => {
  expect(sameQueue(a, b)).toBe(same)
})

describe("queueChoice", () => {
  const printer = { id: "1", queueName: "mine" }

  it("asks for another queue when a new list has the chosen one taken", () => {
    const taken = queue("B", "2")
    expect(
      queueChoice({ ...registering, selected: "b", list: list(2, taken) })
    ).toEqual({ value: null, free: [], taken: [taken], unlisted: "b" })
  })

  it("does not take one accented name for another", () => {
    const choose = (taken: string) =>
      queueChoice({
        ...registering,
        selected: "Área",
        list: list(1, queue(taken, "2")),
      }).value
    expect(choose("área")).toBe("Área")
    expect(choose("ÁREA")).toBeNull()
  })

  it("does not offer a refused queue until a newer list has it free", () => {
    const after = (list?: QueueList) =>
      queueChoice({
        ...registering,
        selected: null,
        refused: [{ name: "a", load: 1 }],
        list,
      })
    for (const old of [undefined, unreachable(2), list(2, queue("b"))]) {
      expect(after(old)).toMatchObject({ value: null, unlisted: "a" })
      expect(names(after(old).free)).not.toContain("a")
    }
    expect(after(list(1, queue("a")))).toMatchObject({
      free: [],
      taken: [{ name: "a", linkedPrinterName: "outra impressora" }],
    })
    expect(after(list(2, queue("A")))).toEqual({
      value: null, // The visitor chooses it again.
      free: [queue("A")],
      taken: [],
    })
  })

  it("keeps a queue as last seen when newer lists do not have it", () => {
    const edit = (seen: Queue, refused: RefusedQueue[]) =>
      queueChoice({
        printer,
        selected: null,
        refused,
        saving: false,
        list: unreachable(3, list(2, seen)),
      })
    // "mine" was refused and then confirmed as the link; "b" was refused later.
    const lifted = [
      { name: "mine", load: 1 },
      { name: "b", load: 2 },
    ]
    // The model is not in the last list, so the form does not show it.
    expect(edit(queue("MINE", "1"), lifted).current).toEqual({ name: "mine" })
    expect(edit(queue("MINE", "2"), []).current).toBeUndefined()
  })

  it("shows two spellings of one queue as one", () => {
    const both = list(1, queue("b"), queue("B"))
    expect(queueChoice({ ...registering, selected: "B", list: both })).toEqual({
      value: "b",
      free: [queue("b")],
      taken: [],
    })
  })

  it("remembers every refused queue, not only the last one", () => {
    const refused = [
      { name: "mine", load: 1 },
      { name: "b", load: 2 },
    ]
    expect(
      queueChoice({
        printer,
        selected: null,
        refused,
        saving: false,
        list: unreachable(3),
      })
    ).toEqual({ value: null, free: [], taken: [], unlisted: "b" })
  })

  it("keeps the link of the printer unless another one has the queue", () => {
    const edit = (...queues: Queue[]) =>
      queueChoice({
        ...registering,
        printer,
        selected: "mine",
        list: list(1, ...queues),
      })
    expect(edit()).toMatchObject({ value: "mine", current: { name: "mine" } })
    expect(edit(queue("MINE", "1"))).toEqual({
      value: "mine",
      current: { name: "mine", model: "Model of MINE" },
      free: [],
      taken: [],
    })
    // Another tab gave this printer another queue.
    const moved = edit(queue("Mine", "2"), queue("other", "1"))
    expect(moved).toMatchObject({ value: null, unlisted: "mine" })
    expect(moved.current).toBeUndefined()
    expect(names(moved.free)).toEqual(["other"])
  })

  it("keeps the choice while saving: it can be linked to this printer", () => {
    expect(
      queueChoice({
        ...registering,
        selected: "b",
        saving: true,
        list: list(2, queue("B", "2")),
      })
    ).toMatchObject({ value: "b", unlisted: "b" })
  })

  it("follows the spelling of a new list", () => {
    expect(
      queueChoice({ ...registering, selected: "b", list: list(2, queue("B")) })
    ).toEqual({ value: "B", free: [queue("B")], taken: [] })
  })

  it("only offers what the API can accept, after any lists and refusals", () => {
    const random = generator(20261228)
    const pick = <T>(values: T[]) =>
      values[Math.floor(random() * values.length)]
    const pool = ["a", "A", "b", "B", "Área", "área", "ÁREA"]
    const seen = { lost: 0, refused: 0, lifted: 0, current: 0, unlisted: 0 }

    for (let i = 0; i < 2000; i++) {
      const printer = pick([
        undefined,
        { id: "1", queueName: null },
        { id: "1", queueName: pick(pool) },
      ])
      // What the API said last of each queue, by key.
      const taken = new Map<string, boolean>()
      const refusedAt = new Map<string, number>()
      const refused: RefusedQueue[] = []
      let list: QueueList | undefined
      let load = 1
      const events: unknown[] = []

      for (let step = Math.floor(random() * 6); step > 0; step--) {
        if (random() < 0.4) {
          const name = pick(pool)
          refused.push({ name, load })
          refusedAt.set(queueKey(name), load)
          taken.set(queueKey(name), true)
          events.push({ refused: name, load })
          // Without a new load, the next list is from before the refusal.
          if (random() < 0.8) load++
          continue
        }
        const owner = new Map(
          pool.map((n) => [queueKey(n), pick([null, null, "1", "2"])])
        )
        const queues = pool
          .filter(() => random() < 0.4)
          .map((n) => queue(n, owner.get(queueKey(n))))
        const reachable = queues.length > 0
        list = queueList({ reachable, simulated: false, queues }, load, list)
        for (const { name, linkedPrinterId } of queues) {
          const key = queueKey(name)
          if ((refusedAt.get(key) ?? 0) >= load) continue
          taken.set(
            key,
            linkedPrinterId !== null && linkedPrinterId !== printer?.id
          )
        }
        events.push({ queues, load })
        load++
      }
      const selected = pick<string | null>([null, NO_QUEUE, ...pool])
      const saving = random() < 0.3
      const choice = queueChoice({ list, printer, selected, refused, saving })
      const { value, current, free, unlisted } = choice
      const label = JSON.stringify({ printer, events, selected, saving })
      const forbidden = (name: string) => taken.get(queueKey(name)) ?? false

      const offered = [...(current ? [current.name] : []), ...names(free)]
      const options = [...offered, ...(unlisted ? [unlisted] : [])]
      expect(offered.filter(forbidden), label).toEqual([])
      expect(new Set(options.map(queueKey)).size, label).toBe(options.length)
      // Nothing in the list disappears from the screen, or is there twice.
      const linked = current ? [queueKey(current.name)] : []
      const shown = [...names(free), ...names(choice.taken)].map(queueKey)
      const listed = new Set(names(list?.queues ?? []).map(queueKey))
      expect(shown.toSorted(), label).toEqual(
        [...listed].filter((key) => !linked.includes(key)).toSorted()
      )
      expect(names(choice.taken).every(forbidden), label).toBe(true)
      expect(
        choice.taken.every((q) => q.linkedPrinterName),
        label
      ).toBe(true)

      const link = printer?.queueName
      expect(current?.name, label).toBe(
        link && !forbidden(link) ? link : undefined
      )
      const inList = list?.queues.find((q) => sameQueue(q.name, link ?? ""))
      expect(current?.model, label).toBe(current && inList?.model)

      if (selected === null) expect(value, label).toBeNull()
      else if (selected === NO_QUEUE) expect(value, label).toBe(NO_QUEUE)
      else if (forbidden(selected) && !saving) expect(value, label).toBeNull()
      else expect(sameQueue(value ?? "", selected), label).toBe(true)

      // The select always has the value, and the last choice, as an option.
      if (value) expect(options, label).toContain(value)
      const last = selected ?? refused.at(-1)?.name
      if (last) expect(options.map(queueKey), label).toContain(queueKey(last))

      if (selected && value === null) seen.lost++
      if (refused.some((r) => forbidden(r.name))) seen.refused++
      if (refused.some((r) => !forbidden(r.name))) seen.lifted++
      if (current) seen.current++
      if (unlisted) seen.unlisted++
    }
    // The cases are worth something only if they reach every branch.
    expect(Math.min(...Object.values(seen))).toBeGreaterThan(100)
  })
})

/** Mulberry32: the same numbers in each run. */
function generator(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}
