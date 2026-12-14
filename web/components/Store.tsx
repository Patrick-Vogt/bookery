"use client";
import { createContext, useCallback, useContext, useRef, useState } from "react";
import { message, type Status, type User } from "@/lib/api";

type Store = {
  status: Status;
  user: User;
  refresh: () => Promise<void>;
  query: string;
  setQuery: (q: string) => void;
  say: (text: string) => void;
};

const Context = createContext<Store | null>(null);

export function useStore() {
  const store = useContext(Context);
  if (!store) throw new Error("useStore needs a provider");
  return store;
}

export const StoreProvider = Context.Provider;

export function useToast() {
  const [toast, setToast] = useState("");
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const say = useCallback((text: string) => {
    setToast(text);
    clearTimeout(timer.current);
    // Longer messages, which are mostly errors, stay longer.
    timer.current = setTimeout(() => setToast(""), 2500 + text.length * 50);
  }, []);
  return { toast, say };
}

/** Runs an action and shows its error, so no failure goes unnoticed. */
export function useAction() {
  const { say } = useStore();
  const [busy, setBusy] = useState(false);
  const act = async (work: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await work();
      return true;
    } catch (e) {
      say(message(e));
      return false;
    } finally {
      setBusy(false);
    }
  };
  return { busy, act };
}
