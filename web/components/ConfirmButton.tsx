"use client";
import { useState } from "react";

/** A destructive action takes two taps, so a stray touch does no harm. */
export default function ConfirmButton({ label, confirm, onConfirm }: { label: string; confirm: string; onConfirm: () => void }) {
  const [armed, setArmed] = useState(false);
  return (
    <button type="button" className={armed ? "btn danger" : "btn"} onClick={() => (armed ? onConfirm() : setArmed(true))} onBlur={() => setArmed(false)}>
      {armed ? confirm : label}
    </button>
  );
}
