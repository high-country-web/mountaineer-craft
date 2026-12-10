import { createContext, useContext, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { useRouter } from "next/router";
import { Flex, Spinner, Text } from "@chakra-ui/react";
import { publicPages, requiresMembership, safeReturnTo } from "@/lib/auth";
import type { ProfileUser } from "@/components/profile";

type Session = { user: ProfileUser | null; checkedPath: string | null; loading: boolean };
const SessionContext = createContext<Session>({ user: null, checkedPath: null, loading: true });
export const useSession = () => useContext(SessionContext);

export function AuthProvider({ children }: { children: ReactNode }) {
  const router = useRouter();
  const [session, setSession] = useState<Session>({ user: null, checkedPath: null, loading: true });
  useEffect(() => {
    if (!router.isReady) return;
    if (publicPages.has(router.pathname)) {
      // Reset the route gate while retaining identity on public auth/error screens.
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setSession((previous) => ({
        user: router.pathname === "/logout" ? null : previous.user,
        checkedPath: null,
        loading: false,
      }));
      return;
    }
    let controller: AbortController | undefined;
    let active = true;
    let verifying = false;
    let lastVerifiedAt = 0;
    const protectedPage = requiresMembership(router.pathname);
    async function verify(background = false) {
      if (verifying || (background && Date.now() - lastVerifiedAt < 30000)) return;
      verifying = true;
      controller = new AbortController();
      const signal = controller.signal;
      // Keep a verified page mounted during background checks so widgets retain
      // their state instead of mounting again and repeating their data requests.
      setSession((previous) =>
        previous.user && previous.checkedPath === router.asPath
          ? previous
          : { ...previous, checkedPath: null, loading: true },
      );
      const next = encodeURIComponent(safeReturnTo(router.asPath));
      try {
        const response = await fetch(
          `/api/auth/session${router.pathname === "/me" ? "?include=minecraft" : ""}`,
          { cache: "no-store", signal },
        );
        if (!active || signal.aborted) return;
        if (response.status === 401 || response.status === 403) {
          setSession({ user: null, checkedPath: null, loading: false });
          if (protectedPage)
            await router.replace(
              `${response.status === 401 ? "/login" : "/join-discord"}?next=${next}`,
            );
          else setSession({ user: null, checkedPath: router.asPath, loading: false });
          return;
        }
        if (!response.ok) throw new Error("Membership check unavailable");
        const user = await response.json();
        if (user.in_guild !== true) throw new Error("Invalid membership response");
        lastVerifiedAt = Date.now();
        if (active && !signal.aborted)
          setSession({ user, checkedPath: router.asPath, loading: false });
      } catch {
        if (active && !signal.aborted) {
          if (protectedPage) await router.replace(`/access-unavailable?next=${next}`);
          else setSession((previous) => ({ ...previous, checkedPath: null, loading: false }));
        }
      } finally {
        verifying = false;
      }
    }
    const initial = window.setTimeout(() => void verify(), 0);
    const onFocus = () => {
      void verify(true);
    };
    window.addEventListener("focus", onFocus);
    // Revalidate while a page remains open, as well as on navigation and focus.
    const interval = window.setInterval(() => {
      if (document.visibilityState === "visible") void verify(true);
    }, 60000);
    return () => {
      active = false;
      window.clearTimeout(initial);
      controller?.abort();
      window.removeEventListener("focus", onFocus);
      window.clearInterval(interval);
    };
  }, [router, router.isReady, router.pathname, router.asPath]);
  return <SessionContext.Provider value={session}>{children}</SessionContext.Provider>;
}

export function MemberGate({ children }: { children: ReactNode }) {
  const router = useRouter();
  const session = useSession();
  if (!requiresMembership(router.pathname)) return children;
  if (!session.loading && session.user && session.checkedPath === router.asPath) return children;
  return (
    <Flex
      as="main"
      role="status"
      aria-live="polite"
      minH="calc(100dvh - 94px)"
      align="center"
      justify="center"
      gap={4}
      bg="#090909"
      color="#cccccc"
      px={5}
    >
      <Spinner color="#ffcc00" />
      <Text fontSize="16px">Checking your access…</Text>
    </Flex>
  );
}
