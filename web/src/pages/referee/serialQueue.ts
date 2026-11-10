// Each tap owns one task; a rejected request must not cancel later taps.
export function createSerialQueue() {
  let tail = Promise.resolve();
  return (action: () => Promise<unknown>) => {
    const result = tail.then(action);
    tail = result.then(
      () => undefined,
      () => undefined,
    );
    return result;
  };
}
