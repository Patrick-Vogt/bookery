"use client";
import { useState } from "react";
import { api, fields, message } from "@/lib/api";
import MailForm from "./MailForm";

type Props = { say: (text: string) => void; refresh: () => Promise<void> };

function useSubmit({ say, refresh }: Props, path: string) {
  const [busy, setBusy] = useState(false);
  return {
    busy,
    submit: async (e: React.FormEvent<HTMLFormElement>) => {
      e.preventDefault();
      setBusy(true);
      try {
        await api("POST", path, fields(e.currentTarget));
        await refresh();
      } catch (err) {
        say(message(err));
      }
      setBusy(false);
    },
  };
}

export function Login(props: Props) {
  const { busy, submit } = useSubmit(props, "/login");
  return (
    <main className="welcome">
      <h1>Bookery</h1>
      <form onSubmit={submit}>
        <label>Email<input name="email" type="email" required autoComplete="username" /></label>
        <label>Password<input name="password" type="password" required autoComplete="current-password" /></label>
        <div className="actions">
          <button className="btn primary" disabled={busy}>Sign in</button>
        </div>
      </form>
      <p className="hint">Forgot your password? Ask your admin to set a new one.</p>
    </main>
  );
}

export function Onboarding({ signedIn, done, ...props }: Props & { signedIn: boolean; done: () => void }) {
  const { busy, submit } = useSubmit(props, "/setup");

  if (!signedIn) {
    return (
      <main className="welcome">
        <h1>Set up Bookery</h1>
        <p className="hint">Create the admin account. You can add other people afterwards.</p>
        <form onSubmit={submit}>
          <label>Name<input name="name" required autoComplete="name" /></label>
          <label>Email<input name="email" type="email" required autoComplete="username" /></label>
          <label>Password, at least 8 characters<input name="password" type="password" minLength={8} required autoComplete="new-password" /></label>
          <label>Kindle address (optional)<input name="kindle" type="email" placeholder="name@kindle.com" /></label>
          <div className="actions">
            <button className="btn primary" disabled={busy}>Create account</button>
          </div>
        </form>
      </main>
    );
  }
  return (
    <main className="welcome">
      <h1>Set up email</h1>
      <p className="hint">
        Bookery sends books from this account. Add the sender address to the approved list in your Amazon account,
        or the Kindle will not receive anything.
      </p>
      <MailForm say={props.say} />
      <div className="actions">
        <button className="btn" onClick={done}>Continue to the library</button>
      </div>
    </main>
  );
}
