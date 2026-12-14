"use client";
import { useEffect, useState } from "react";
import { api, message } from "@/lib/api";
import ConfirmButton from "./ConfirmButton";
import { useAction, useStore } from "./Store";

type Settings = { provider: string; model: string; auto: boolean; keySet: boolean };
type Model = { id: string; name: string };

export default function AiForm() {
  const { say, refresh } = useStore();
  const { busy, act } = useAction();
  const [saved, setSaved] = useState<Settings | null>(null);
  const [provider, setProvider] = useState("anthropic");
  const [apiKey, setApiKey] = useState("");
  const [model, setModel] = useState("");
  const [auto, setAuto] = useState(false);
  const [models, setModels] = useState<Model[]>([]);
  const hasKey = !!saved?.keySet && saved.provider === provider;

  useEffect(() => {
    api<Settings>("GET", "/settings/ai").then(
      (s) => {
        setSaved(s);
        setAuto(s.auto);
        setModel(s.model);
        if (s.provider) setProvider(s.provider);
        // The list is always asked from the provider, so it is never out of date.
        if (s.keySet) api<Model[]>("POST", "/settings/ai/models", { provider: s.provider }).then(setModels, (e) => say(message(e)));
      },
      (e) => say(message(e)),
    );
  }, [say]);

  function reset(next: string) {
    setProvider(next);
    setModels([]);
    setModel(saved?.provider === next ? saved.model : "");
    setApiKey("");
  }

  const load = () => act(async () => setModels(await api<Model[]>("POST", "/settings/ai/models", { provider, apiKey })));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    await act(async () => {
      setSaved(await api<Settings>("PUT", "/settings/ai", { provider, apiKey, model, auto }));
      setApiKey("");
      await refresh();
      say("AI settings saved");
    });
  }

  if (!saved) return null;
  return (
    <form onSubmit={save}>
      <label>
        Provider
        <select value={provider} onChange={(e) => reset(e.target.value)}>
          <option value="anthropic">Anthropic</option>
          <option value="openai">OpenAI</option>
        </select>
      </label>
      <label>
        API key
        <input type="password" autoComplete="off" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder={hasKey ? "Unchanged" : ""} />
      </label>
      <div className="actions">
        <button className="btn" type="button" disabled={busy || (!apiKey && !hasKey)} onClick={load}>
          Load models
        </button>
      </div>
      <label>
        Model
        <select required value={models.some((m) => m.id === model) ? model : ""} onChange={(e) => setModel(e.target.value)} disabled={!models.length}>
          <option value="" disabled>{models.length ? "Choose a model" : "Load the models first"}</option>
          {models.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
        </select>
      </label>
      <label className="check">
        <input type="checkbox" checked={auto} onChange={(e) => setAuto(e.target.checked)} />
        Write a synopsis automatically when a book without one is uploaded. This never happens for folder imports or for more than five files at once.
      </label>
      <div className="actions">
        <button className="btn primary" disabled={busy || !models.some((m) => m.id === model)}>Save AI settings</button>
        {saved.keySet && (
          <ConfirmButton
            label="Turn off AI"
            confirm="Remove the key?"
            onConfirm={() => act(async () => {
              await api("DELETE", "/settings/ai");
              setSaved({ provider: "", model: "", auto: false, keySet: false });
              setModels([]);
              setModel("");
              setAuto(false);
              await refresh();
            })}
          />
        )}
      </div>
    </form>
  );
}
