import type { Queue, ServerAnswer } from "@/features/printers/print-server"
import type { Printer } from "@/features/printers/printers"

/** The select needs a value for "no queue"; a queue name is never empty. */
export const NO_QUEUE = ""

/** `load` counts the loads, so an answer can be compared with a refusal. */
export type QueueList = ServerAnswer & { load: number }

/** A queue the API refused as already linked, after `load` had started. */
export type RefusedQueue = { name: string; load: number }

export type QueueChoice = {
  /** The chosen queue; null when the last choice is not allowed anymore. */
  value: string | null
  /** The queue the edited printer is linked to. */
  current?: { name: string; model?: string }
  free: Queue[]
  /** They belong to other printers. */
  taken: Queue[]
  /**
   * The last choice, when it is none of the options above. It has to be an
   * option anyway: without it the select goes back to its first value by itself.
   */
  unlisted?: string
}

/** The names of one queue have the same key. Mirrors QueueKey in the API. */
export function queueKey(name: string) {
  return name.replace(/[A-Z]/g, (letter) => letter.toLowerCase())
}

export function sameQueue(a: string, b: string) {
  return queueKey(a) === queueKey(b)
}

/** What the queue field of the printer form shows and offers. */
export function queueChoice({
  list,
  printer,
  selected,
  refused,
  saving,
}: {
  /** The last list that arrived, from before a failure or not. */
  list?: QueueList
  /** The printer being edited. */
  printer?: Pick<Printer, "id" | "queueName">
  /** null after the API refused the choice. */
  selected: string | null
  refused: RefusedQueue[]
  saving: boolean
}): QueueChoice {
  const queues = list?.queues ?? []
  const listed = (name: string) => queues.find((q) => sameQueue(q.name, name))
  const isLinkedToOther = ({ linkedPrinterId }: Queue) =>
    linkedPrinterId !== null && linkedPrinterId !== printer?.id
  // Only a newer list with the queue in it says that it is free again.
  const isRefused = (name: string) =>
    refused.some(
      (r) =>
        sameQueue(r.name, name) && !(list && list.load > r.load && listed(name))
    )
  const isTaken = (name: string) => {
    const queue = listed(name)
    return isRefused(name) || (queue !== undefined && isLinkedToOther(queue))
  }

  const link = printer?.queueName
  // The link stays a choice when the server does not list the queue.
  const current =
    link && !isTaken(link)
      ? { name: link, model: listed(link)?.model }
      : undefined
  const free = queues.filter(
    ({ name }) => !isTaken(name) && !(current && sameQueue(name, current.name))
  )
  const taken = queues
    .filter(({ name }) => isTaken(name))
    .map((q) =>
      isLinkedToOther(q) ? q : { ...q, linkedPrinterName: "outra impressora" }
    )

  const lastChoice = selected ?? refused.at(-1)?.name ?? NO_QUEUE
  // A new list can spell the name in another way.
  const option = [...(current ? [current] : []), ...free].find(({ name }) =>
    sameQueue(name, lastChoice)
  )
  // While saving, the printer the queue was linked to can be this one.
  const allowed = selected !== null && (saving || !isTaken(selected))
  return {
    value: allowed ? (option?.name ?? selected) : null,
    current,
    free,
    taken,
    unlisted: option ? undefined : lastChoice || undefined,
  }
}
