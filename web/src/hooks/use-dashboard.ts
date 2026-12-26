import { useCallback, useEffect, useRef, useState } from "react";
import { api, forgetSession, hasSession, rememberSession } from "../lib/api";
import type { Config, Operation, State } from "../lib/types";
export function useDashboard() {
  const [state, setState] = useState<State>();
  const [draft, setDraft] = useState<Config>();
  const [online, setOnline] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [result, setResult] = useState<unknown>();
  const csrf = useRef("");
  const lifetime = useRef<AbortController | null>(null);
  const running = useRef(false);
  const connected = useRef(false);
  const dirty =
    !!state &&
    !!draft &&
    JSON.stringify(draft) !== JSON.stringify(state.saved.config);
  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    async function boot() {
      try {
        const token = new URLSearchParams(location.hash.slice(1)).get("token");
        if (token) history.replaceState(null, "", location.pathname);
        const session = await api<{ csrf: string; session?: string }>(
          "session",
          token ? { token } : undefined,
          "",
          controller.signal,
        );
        if (token) {
          if (!session.session)
            throw new Error("Dashboard session was not issued.");
          rememberSession(session.session);
        }
        csrf.current = session.csrf;
        const next = await api<State>(
          "state",
          undefined,
          "",
          controller.signal,
        );
        if (!next.saved?.config || !next.active?.config)
          throw new Error("Raymond returned an incomplete state.");
        setState((prev) => prev ?? next);
        setDraft(
          (prev) =>
            prev ??
            (next.saved.error ? undefined : structuredClone(next.saved.config)),
        );
        if (next.saved.error)
          setNotice("Saved configuration: " + next.saved.error);
        else if (next.active.error)
          setNotice("Active configuration: " + next.active.error);
        setOnline(true);
        connected.current = true;
        if (
          next.operation &&
          ["queued", "running"].includes(next.operation.status)
        ) {
          running.current = true;
          setBusy(true);
          try {
            const completed = await monitorOperation(
              next.operation,
              controller.signal,
              setNotice,
              () => setOnline(false),
            );
            if (completed.status !== "succeeded")
              throw new Error(completed.error || "The operation failed.");
            const current = await api<State>(
              "state",
              undefined,
              "",
              controller.signal,
            );
            setState(current);
            setDraft(
              current.saved.error
                ? undefined
                : structuredClone(current.saved.config),
            );
            setNotice("Operation completed.");
            setOnline(true);
            connected.current = true;
          } finally {
            running.current = false;
            setBusy(false);
          }
        }
      } catch (error) {
        if (!controller.signal.aborted) {
          setOnline(false);
          connected.current = false;
          setNotice(
            (error as Error).message +
              " Open this page with raymond dashboard to connect securely.",
          );
        }
      }
    }
    void boot();
    const interval = setInterval(() => {
      if (!running.current && !connected.current && hasSession()) void boot();
    }, 10000);
    return () => {
      controller.abort();
      clearInterval(interval);
    };
  }, []);
  useEffect(() => {
    const warn = (event: BeforeUnloadEvent) => {
      if (dirty) {
        event.preventDefault();
        event.returnValue = "";
      }
    };
    addEventListener("beforeunload", warn);
    return () => removeEventListener("beforeunload", warn);
  }, [dirty]);
  const submit = useCallback(
    async (action: string, extra: Record<string, unknown> = {}) => {
      if (running.current || !online) return;
      if (dirty && action !== "save") {
        setNotice(
          "Save & Apply or discard your browser draft before running a system action.",
        );
        return;
      }
      running.current = true;
      setBusy(true);
      setNotice("Raymond is working…");
      const signal = lifetime.current?.signal;
      try {
        let op = await api<Operation>(
          "operations",
          { action, ...extra },
          csrf.current,
          signal,
        );
        if (action === "stop") {
          // Stopping ends every session, and nothing answers here afterwards.
          forgetSession();
          csrf.current = "";
          connected.current = false;
          setOnline(false);
          setNotice(
            "Raymond is stopping. Run raymond start and then raymond dashboard to return.",
          );
          return;
        }
        op = await monitorOperation(
          op,
          signal,
          setNotice,
          () => setOnline(false),
          action === "save" &&
            draft?.main_domain !== state?.active.config.main_domain,
        );
        if (op.status !== "succeeded")
          throw new Error(
            op.error ||
              "The operation failed. Your saved changes may still be pending.",
          );
        const next = await api<State>("state", undefined, "", signal);
        setState(next);
        setDraft(
          next.saved.error ? undefined : structuredClone(next.saved.config),
        );
        setOnline(true);
        connected.current = true;
        if (op.result !== undefined) setResult(op.result);
        setNotice(
          action === "save"
            ? "Your workspace is up to date. Changes saved and applied."
            : "Operation completed.",
        );
      } catch (error) {
        if (!signal?.aborted) {
          setNotice((error as Error).message);
          try {
            const next = await api<State>("state", undefined, "", signal);
            setState((previous) =>
              action === "save" && previous
                ? { ...previous, active: next.active, pending: next.pending }
                : next,
            );
          } catch {
            setOnline(false);
            connected.current = false;
          }
        }
      } finally {
        running.current = false;
        setBusy(false);
      }
    },
    [dirty, online, draft, state],
  );
  return {
    state,
    draft,
    setDraft,
    online,
    busy,
    notice,
    setNotice,
    result,
    dirty,
    submit,
    signOut: async () => {
      try {
        await api("session", undefined, csrf.current, undefined, "DELETE");
      } catch (error) {
        setNotice((error as Error).message);
        return;
      }
      forgetSession();
      csrf.current = "";
      connected.current = false;
      setOnline(false);
      setNotice("Signed out. Run raymond dashboard to authorize this browser.");
    },
    discard: () => {
      if (state) setDraft(structuredClone(state.saved.config));
      setNotice("Browser draft discarded.");
    },
  };
}
export type Dashboard = ReturnType<typeof useDashboard>;

async function monitorOperation(
  op: Operation,
  signal: AbortSignal | undefined,
  progress: (message: string) => void,
  disconnected: () => void,
  hostnameChanges = false,
): Promise<Operation> {
  let failures = 0;
  const deadline = Date.now() + 15 * 60 * 1000;
  while (["queued", "running"].includes(op.status)) {
    if (Date.now() > deadline)
      throw new Error(
        "This operation is still pending. Reconnect to check its status.",
      );
    progress(op.phase || "Applying changes. Raymond may briefly reconnect…");
    await new Promise((resolve) => setTimeout(resolve, 750));
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    try {
      op = await api<Operation>(
        "operations/" + encodeURIComponent(op.id),
        undefined,
        "",
        signal,
      );
      failures = 0;
    } catch {
      disconnected();
      // A new dashboard hostname makes this page's address stop answering. Allow
      // time for a failed activation to restore the old one before giving up.
      if (hostnameChanges && ++failures > 30)
        throw new Error(
          "The dashboard hostname changed. Run raymond dashboard to reopen it.",
        );
    }
  }
  return op;
}
