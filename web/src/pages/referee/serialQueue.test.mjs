import test from "node:test";
import assert from "node:assert/strict";
import { createSerialQueue } from "./serialQueue.ts";

test("rapid taps wait in order and run once after a failed request", async () => {
  const enqueue = createSerialQueue();
  const calls = [];
  let release;
  const waiting = new Promise((resolve) => {
    release = resolve;
  });
  const first = enqueue(async () => {
    calls.push("first");
    await waiting;
    throw new Error("failed");
  });
  const handled = assert.rejects(first, /failed/);
  const second = enqueue(async () => {
    calls.push("second");
  });
  const third = enqueue(async () => {
    calls.push("third");
  });
  await Promise.resolve();
  assert.deepEqual(calls, ["first"]);
  release();
  await Promise.all([handled, second, third]);
  assert.deepEqual(calls, ["first", "second", "third"]);
});
