import { useCallback, useRef, useState } from "react";
import { ApiError } from "../../api";
import { createSerialQueue } from "./serialQueue";

export interface PanelQueue {
  enqueue: (action: () => Promise<unknown>) => void;
  pending: number;
  errors: string[];
  clearErrors: () => void;
}

/**
 * Sends a panel's taps one at a time, in order, without blocking the next tap. A
 * lost connection is never retried: the server may already have applied the request.
 */
export function usePanelQueue(): PanelQueue {
  const runInOrder = useRef(createSerialQueue());
  const [pending, setPending] = useState(0);
  const [errors, setErrors] = useState<string[]>([]);
  const clearErrors = useCallback(() => setErrors([]), []);

  function enqueue(action: () => Promise<unknown>) {
    setPending((count) => count + 1);
    void runInOrder.current(async () => {
      try {
        await action();
      } catch (failure) {
        const message =
          failure instanceof ApiError
            ? `操作失敗：${failure.message}`
            : "連線中斷，操作結果不明，請核對即時分數後再操作。";
        setErrors((previous) => [...previous, message]);
      } finally {
        setPending((count) => count - 1);
      }
    });
  }

  return { enqueue, pending, errors, clearErrors };
}
