import type { Metadata } from "next";
import { Bricolage_Grotesque, Figtree } from "next/font/google";
import Shell from "@/components/Shell";
import "./globals.css";

// next/font downloads these at build time, so a local install needs no font CDN.
const display = Bricolage_Grotesque({ subsets: ["latin"], variable: "--font-display", axes: ["opsz", "wdth"] });
const body = Figtree({ subsets: ["latin"], variable: "--font-body" });

export const metadata: Metadata = { title: "Bookery" };

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className={`${display.variable} ${body.variable}`}>
      <body>
        <Shell>{children}</Shell>
      </body>
    </html>
  );
}
