"use client";

/**
 * Top navigation. Highlights the active route so Board and Deploy views are
 * reachable from anywhere in the viewer.
 */

import Link from "next/link";
import { usePathname } from "next/navigation";
import styles from "./nav.module.css";

const LINKS = [
  { href: "/", label: "Board" },
  { href: "/deploy", label: "Deploy" },
  { href: "/swarm", label: "Swarm" },
] as const;

export function Nav() {
  const pathname = usePathname();
  return (
    <nav className={styles.nav} aria-label="Primary">
      <span className={styles.brand} style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
        <svg width="22" height="22" viewBox="0 0 128 128" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
          <defs>
            <linearGradient id="ukar-vw-edge" x1="16" y1="12" x2="112" y2="116" gradientUnits="userSpaceOnUse">
              <stop offset="0%" stopColor="#0EA5E9" />
              <stop offset="50%" stopColor="#10B981" />
              <stop offset="100%" stopColor="#F5B041" />
            </linearGradient>
          </defs>
          <polygon points="64,6 114,35 114,93 64,122 14,93 14,35" fill="#0A1424" stroke="url(#ukar-vw-edge)" strokeWidth="4" strokeLinejoin="round" />
          <polygon points="64,22 98,42 98,86 64,106 30,86 30,42" fill="#0E1B31" stroke="#1E3354" strokeWidth="1.5" />
          <path d="M64 22 L64 56 M30 42 L50 56 M98 42 L78 56 M30 86 L50 76 M98 86 L78 76" stroke="#1E3354" strokeWidth="2" strokeLinecap="round" />
          <path d="M44 40 V68 C44 82 52 90 64 90 C76 90 84 82 84 68 V40" stroke="#F8FAFC" strokeWidth="10" strokeLinecap="round" />
          <path d="M58 50 L68 58 L58 66" stroke="#0EA5E9" strokeWidth="4.5" strokeLinecap="round" strokeLinejoin="round" />
          <path d="M52 100 H76" stroke="#E11D48" strokeWidth="3.5" strokeLinecap="round" />
          <circle cx="64" cy="22" r="5.5" fill="#F472B6" stroke="#0A1424" strokeWidth="2" />
          <circle cx="30" cy="42" r="5.5" fill="#0EA5E9" stroke="#0A1424" strokeWidth="2" />
          <circle cx="98" cy="42" r="5.5" fill="#F5B041" stroke="#0A1424" strokeWidth="2" />
          <circle cx="30" cy="86" r="5.5" fill="#10B981" stroke="#0A1424" strokeWidth="2" />
          <circle cx="98" cy="86" r="5.5" fill="#E11D48" stroke="#0A1424" strokeWidth="2" />
        </svg>
        Ukar
      </span>
      {LINKS.map((l) => {
        const active = l.href === "/" ? pathname === "/" : pathname.startsWith(l.href);
        return (
          <Link
            key={l.href}
            href={l.href}
            className={`${styles.link} ${active ? styles.active : ""}`}
            aria-current={active ? "page" : undefined}
          >
            {l.label}
          </Link>
        );
      })}
    </nav>
  );
}
