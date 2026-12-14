"use client";
import { useEffect, useState } from "react";
import { api, fields, message } from "@/lib/api";

type Settings = { host: string; port: number; security: string; username: string; from: string; passwordSet: boolean };

export default function MailForm({ say }: { say: (text: string) => void }) {
  const [settings, setSettings] = useState<Settings | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api<Settings>("GET", "/settings/mail").then(setSettings, (e) => say(message(e)));
  }, [say]);

  if (!settings) return null;

  // "Send test" saves first, so it always tests what is on screen.
  async function save(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const test = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "test";
    const form = e.currentTarget;
    const data = fields(form);
    setBusy(true);
    try {
      setSettings(await api<Settings>("PUT", "/settings/mail", { ...data, port: Number(data.port) }));
      (form.elements.namedItem("password") as HTMLInputElement).value = "";
      if (test) {
        const { sentTo } = await api<{ sentTo: string }>("POST", "/settings/mail/test");
        say(`Test mail sent to ${sentTo}`);
      } else {
        say("Mail settings saved");
      }
    } catch (err) {
      say(message(err));
    }
    setBusy(false);
  }

  return (
    <form onSubmit={save}>
      <label>Mail server<input name="host" required defaultValue={settings.host} placeholder="smtp.example.com" /></label>
      <label>Port<input name="port" type="number" min={1} max={65535} required defaultValue={settings.port} /></label>
      <label>
        Encryption
        <select name="security" defaultValue={settings.security}>
          <option value="starttls">STARTTLS (usually port 587)</option>
          <option value="tls">TLS (usually port 465)</option>
          <option value="none">None</option>
        </select>
      </label>
      <label>Username<input name="username" defaultValue={settings.username} autoComplete="off" /></label>
      <label>
        Password
        <input name="password" type="password" autoComplete="new-password" placeholder={settings.passwordSet ? "Unchanged" : ""} />
      </label>
      <label>Sender address<input name="from" type="email" required defaultValue={settings.from} /></label>
      <div className="actions">
        <button className="btn primary" disabled={busy}>Save mail settings</button>
        <button className="btn" disabled={busy} value="test">Save and send test</button>
      </div>
    </form>
  );
}
