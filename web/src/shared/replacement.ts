import { useEffect, useLayoutEffect, useRef, useState, type FocusEvent } from "react";
import type { Gate } from "@/gen/tsune/v1/jobs_pb";
import { timestampISO } from "./timestamp";

const pauseMillis = 1000;

export function gateKey(gate: Gate | undefined): string {
  return `${gate?.runId ?? ""}:${gate?.step ?? ""}:${timestampISO(gate?.waitingSince)}`;
}

// A click that was on its way to one gate or commit must not decide another one that took its place on the screen.
export function usePauseAfterReplacement(places: string[]): boolean {
  const [shown, setShown] = useState(places);
  const [replacements, setReplacements] = useState(0);
  const [over, setOver] = useState(0);
  if (places.length !== shown.length || places.some((place, at) => place !== shown[at])) {
    setShown(places);
    if (places.some((place, at) => at < shown.length && place !== shown[at])) setReplacements(replacements + 1);
  }
  useEffect(() => {
    if (!replacements) return undefined;
    const timer = window.setTimeout(() => setOver(replacements), pauseMillis);
    return () => window.clearTimeout(timer);
  }, [replacements]);
  return replacements !== over;
}

// Spread the result on the element that shows the gate or the commit, and mark the parent of the buttons that decide with data-decides.
export function useFocusAfterReplacement<E extends HTMLElement>(shown: string) {
  const ref = useRef<E>(null);
  const inside = useRef(false);
  const before = useRef(shown);
  useLayoutEffect(() => {
    if (before.current === shown) return;
    before.current = shown;
    const active = document.activeElement;
    const lost = inside.current && (!active || active === document.body);
    const decides = ref.current?.contains(active) && active?.closest("[data-decides]");
    if (lost || decides) ref.current?.focus({ preventScroll: true });
  }, [shown]);
  return {
    ref,
    tabIndex: -1,
    onFocus: () => { inside.current = true; },
    onBlur: ({ target, relatedTarget }: FocusEvent<E>) => {
      // A window that loses the focus keeps its active element.
      if (target !== document.activeElement && !ref.current?.contains(relatedTarget)) inside.current = false;
    },
  };
}
