import type { ReactNode } from "react";
import { Providers } from "./providers";
import { Nav } from "./nav";

export const metadata = {
  title: "Ukar Viewer",
  description: "Live view of ukar-core — kanban board and deploy state over tRPC.",
};

/** Root layout — nav + the tRPC / react-query providers. */
export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en">
      <body style={{ margin: 0 }}>
        <Providers>
          <Nav />
          {children}
        </Providers>
      </body>
    </html>
  );
}
