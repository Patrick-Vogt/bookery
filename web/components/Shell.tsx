"use client";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { api, message, SIGNED_OUT, type Status } from "@/lib/api";
import { Login, Onboarding } from "./Welcome";
import { StoreProvider, useToast } from "./Store";

export default function Shell({ children }: { children: React.ReactNode }) {
  const [status, setStatus] = useState<Status | null>(null);
  const [problem, setProblem] = useState("");
  const [onboarding, setOnboarding] = useState(false);
  const [query, setQuery] = useState("");
  const { toast, say } = useToast();
  const path = usePathname();
  const router = useRouter();

  const refresh = useCallback(async () => {
    try {
      const next = await api<Status>("GET", "/status");
      setStatus(next);
      setProblem("");
      if (next.setupNeeded) setOnboarding(true);
    } catch (e) {
      setProblem(message(e));
    }
  }, []);

  useEffect(() => {
    refresh();
    addEventListener(SIGNED_OUT, refresh);
    return () => removeEventListener(SIGNED_OUT, refresh);
  }, [refresh]);

  const bubble = toast && <div className="toast" role="status">{toast}</div>;

  if (!status) {
    return (
      <main className="welcome">
        <p>{problem || "Loading"}</p>
        {problem && <button className="btn" onClick={refresh}>Try again</button>}
      </main>
    );
  }
  if (onboarding) {
    return (
      <>
        <Onboarding signedIn={!!status.user} say={say} refresh={refresh} done={() => setOnboarding(false)} />
        {bubble}
      </>
    );
  }
  const user = status.user;
  if (!user) {
    return (
      <>
        <Login say={say} refresh={refresh} />
        {bubble}
      </>
    );
  }

  const links = [
    { href: "/", label: "Library" },
    { href: "/add/", label: "Add books" },
    ...(user.role === "admin" ? [{ href: "/people/", label: "People" }] : []),
    { href: "/settings/", label: "Settings" },
  ];
  const here = (href: string) => path.replace(/\/?$/, "/") === href;

  return (
    <StoreProvider value={{ status, user, refresh, query, setQuery, say }}>
      {/* A different person gets fresh pages, not the previous one's data. */}
      <main key={user.id}>
        <header>
          <div className="logo">Bookery</div>
          <input
            className="search"
            type="search"
            placeholder="Search title, author or series"
            aria-label="Search title, author or series"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              if (path !== "/") router.push("/");
            }}
          />
          <Link className="me" href="/settings/">
            <span className="dot">{user.name[0]}</span>
            {user.name}
          </Link>
        </header>
        {children}
      </main>
      <nav>
        {links.map((l) => (
          <Link key={l.href} href={l.href} aria-current={here(l.href) ? "page" : undefined}>
            {l.label}
          </Link>
        ))}
      </nav>
      {bubble}
    </StoreProvider>
  );
}
