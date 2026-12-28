import { expect, it } from "vitest"

import {
  afterChange,
  afterFailure,
  hasFailed,
  type Loaded,
} from "@/hooks/use-load"

const add = (item: string) => (list: string[] | undefined) => [
  ...(list ?? []),
  item,
]

const success = (data: string[], stale = false): Loaded<string[]> => ({
  status: "success",
  data,
  stale,
})

it.each<[Loaded<string[]>, Loaded<string[]>]>([
  [{ status: "loading" }, { status: "error" }],
  [{ status: "error" }, { status: "error" }],
  [{ status: "loading", data: ["a"] }, success(["a"], true)],
  [success(["a"]), success(["a"], true)],
])("keeps what is known when a load fails (%#)", (state, expected) => {
  expect(afterFailure(state)).toEqual(expected)
  expect(hasFailed(expected)).toBe(true)
})

it.each<[Loaded<string[]>, Loaded<string[]>]>([
  [{ status: "loading" }, success(["new"])],
  [{ status: "error" }, success(["new"], true)],
  [{ status: "loading", data: ["a"] }, success(["a", "new"])],
  [success(["a"]), success(["a", "new"])],
  [success(["a"], true), success(["a", "new"], true)],
])("keeps a confirmed change and the failure (%#)", (state, expected) => {
  expect(afterChange(state, add("new"))).toEqual(expected)
})

it("changes nothing when there is nothing to change", () => {
  const state: Loaded<string[]> = { status: "error" }
  expect(afterChange(state, (list) => list)).toBe(state)
})
