'use client';

import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import { useState, type ReactNode } from 'react';

import { RequireSignedIn } from '@/components/guards';
import { IdleGuard } from '@/components/idle-guard';
import { Button } from '@/components/ui/button';
import { NavIcon, type IconName } from '@/components/ui/nav-icon';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { groupOpen, setGroupOpen, useMenuPrefs } from '@/lib/menu-prefs';
import type { Facility } from '@/lib/models';
import { isActive, navFor, roleSummary } from '@/lib/nav';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function DashboardLayout({ children }: { children: ReactNode }) {
  return (
    <RequireSignedIn>
      <Shell>{children}</Shell>
    </RequireSignedIn>
  );
}

/**
 * The frame every signed-in page sits in: who you are, which organization you
 * are working in, and the menu for what you may do.
 */
function Shell({ children }: { children: ReactNode }) {
  const session = useSession();
  const router = useRouter();
  const pathname = usePathname();

  const [switching, setSwitching] = useState(false);
  /** The menu on a phone, where it is closed until asked for. A wide screen always shows it. */
  const [menuOpen, setMenuOpen] = useState(false);

  // Somebody limited to some sites sees the menu for the types of those sites. Until they are read
  // those items stay hidden; if they cannot be read at all, nothing is hidden on their account.
  const siteLimited =
    session.me?.permissions.some((p) => !p.all_facilities) === true && session.can('facility.read');
  const sites = useResource<Facility[]>(
    () => (siteLimited ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [siteLimited, session.activeOrganizationId],
  );
  const nav = navFor(session, siteLimited && !sites.error ? sites.value : undefined);
  const prefs = useMenuPrefs();
  const links = nav.reduce((n, g) => n + g.items.length, 0);
  const role = roleSummary(session);
  const { organizations, activeOrganization, activeOrganizationId } = session;

  /**
   * Switching organization re-issues the access token, so the menu and every
   * page reload from the new permissions. Back to the home page, because the
   * page we were on may not exist for the new organization.
   */
  const choose = async (id: string) => {
    if (id === (activeOrganizationId ?? '')) return;
    setSwitching(true);
    try {
      await session.switchOrganization(id || null);
      setMenuOpen(false);
      router.push('/');
    } finally {
      setSwitching(false);
    }
  };

  const [signingOut, setSigningOut] = useState(false);
  const signOut = async () => {
    setSigningOut(true);
    try {
      await session.signOut();
      router.replace('/login');
    } finally {
      setSigningOut(false);
    }
  };

  const closeMenu = () => setMenuOpen(false);

  return (
    <div className="min-h-dvh bg-brand-soft/25">
      <IdleGuard />
      {/* Top bar */}
      <header className="sticky top-0 z-20 border-b border-line bg-white print:hidden">
        <div className="flex items-center gap-3 px-4 py-3">
          <button
            type="button"
            aria-expanded={menuOpen}
            aria-controls="sidebar-nav"
            onClick={() => setMenuOpen((open) => !open)}
            className="inline-flex items-center gap-2 rounded-field border border-line px-3 py-1.5 text-sm font-semibold text-ink lg:hidden"
          >
            <svg
              viewBox="0 0 24 24"
              className="size-[18px]"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.8"
              strokeLinecap="round"
              aria-hidden="true"
            >
              <path d={menuOpen ? 'M6 6l12 12 M18 6L6 18' : 'M4 7h16 M4 12h16 M4 17h16'} />
            </svg>
            Menu
          </button>
          <Link href="/" className="text-lg font-extrabold tracking-tight text-brand-dark">
            Kawaa
          </Link>

          {organizations.length > 1 || session.isPlatformAdmin ? (
            <label className="ml-2 flex items-center gap-2 text-sm">
              <span className="sr-only">Organization</span>
              <Select
                className="w-64 rounded-field border border-line bg-white px-2.5 py-1.5 text-sm font-semibold text-ink"
                value={activeOrganizationId ?? ''}
                disabled={switching}
                onChange={(id) => void choose(id)}
                placeholder={
                  session.isPlatformAdmin
                    ? 'Platform (all organizations)'
                    : session.mustChooseOrganization
                      ? 'Choose an organization…'
                      : undefined
                }
                options={organizations.map((o) => ({ value: o.id, label: o.name }))}
              />
            </label>
          ) : activeOrganization ? (
            <span className="ml-2 rounded-full bg-brand-soft px-3 py-1 text-sm font-semibold text-brand-dark">
              {activeOrganization.name}
            </span>
          ) : session.inAdminMode ? (
            <span className="ml-2 rounded-full bg-accent-soft px-3 py-1 text-sm font-semibold text-accent">
              {session.adminLevel === 'national'
                ? session.adminCountryCodes.join(', ') || 'Country'
                : 'Platform'}
            </span>
          ) : null}

          <div className="ml-auto flex items-center gap-3">
            {/* For everyone signed in, whatever their menu: whoever sets up a phone needs it. */}
            <Link
              href="/get-app"
              aria-current={pathname === '/get-app' ? 'page' : undefined}
              onClick={closeMenu}
              className={`inline-flex items-center gap-2 rounded-field border border-line px-3 py-1.5 text-sm font-semibold no-underline hover:bg-brand-soft/60 ${
                pathname === '/get-app' ? 'bg-brand-soft text-brand-dark' : 'text-ink'
              }`}
            >
              <NavIcon name="phone" />
              {/* The words are kept for screen readers where there is room for the icon alone. */}
              <span className="sr-only sm:not-sr-only">Get the app</span>
            </Link>
            <Link
              href="/account"
              aria-label={`My account: ${session.user?.full_name ?? ''}, ${role}`}
              aria-current={pathname === '/account' ? 'page' : undefined}
              onClick={closeMenu}
              className={`flex items-center gap-2 rounded-field px-2 py-1 text-right no-underline hover:bg-brand-soft/60 ${
                pathname === '/account' ? 'bg-brand-soft' : ''
              }`}
            >
              {/* On a small screen the icon stands for the name and role. */}
              <span className="hidden sm:block">
                <span className="block text-sm font-semibold text-ink">
                  {session.user?.full_name}
                </span>
                <span className="block text-xs text-muted">{role}</span>
              </span>
              <span className="inline-flex rounded-full border border-line p-1.5 text-brand-dark">
                <NavIcon name="badge" />
              </span>
            </Link>
            <Button variant="ghost" size="sm" busy={signingOut} onPress={() => void signOut()}>
              Sign out
            </Button>
          </div>
        </div>
      </header>

      <div className="flex flex-col lg:flex-row">
        {/*
          A column flush with the left edge of the screen and as tall as the window, so no space
          is left around it. On a phone it is closed behind the Menu button and opens as a list
          under the top bar: two dozen links in one scrolling row was not usable.
        */}
        <nav
          id="sidebar-nav"
          aria-label="Sections"
          className={`${menuOpen ? 'block' : 'hidden'} border-b border-line bg-white px-4 py-3 lg:sticky lg:top-[3.75rem] lg:block lg:h-[calc(100dvh-3.75rem)] lg:w-56 lg:shrink-0 lg:overflow-y-auto lg:border-r lg:border-b-0 lg:px-3 lg:py-4 print:hidden`}
        >
          <ul className="flex flex-col gap-0.5">
            <li>
              <SidebarLink
                href="/"
                label="Home"
                icon="home"
                active={pathname === '/'}
                onNavigate={closeMenu}
              />
            </li>
          </ul>
          {nav.map((group) => {
            const only = group.items.length === 1 ? group.items[0] : undefined;
            // A heading to open for a single link would only be in the way: the link stands alone.
            if (only) {
              return (
                <ul key={group.label} className="mt-2">
                  <li>
                    <SidebarLink
                      href={only.path}
                      label={only.label}
                      icon={only.icon}
                      active={isActive(only, pathname)}
                      onNavigate={closeMenu}
                    />
                  </li>
                </ul>
              );
            }
            const current = group.items.some((item) => isActive(item, pathname));
            const open = groupOpen(prefs, group.label, current, links);
            const id = groupId(group.label);
            return (
              <div key={group.label} className="mt-2">
                <div id={id}>
                  <button
                    type="button"
                    aria-expanded={open}
                    aria-controls={`${id}-links`}
                    onClick={() => setGroupOpen(group.label, !open)}
                    className={`flex w-full items-center justify-between gap-2 rounded-field px-3 py-1.5 text-[11px] font-semibold tracking-wide uppercase hover:bg-brand-soft/60 ${
                      current ? 'text-brand-dark' : 'text-muted'
                    }`}
                  >
                    {group.label}
                    <svg
                      viewBox="0 0 24 24"
                      className={`size-4 transition-transform ${open ? 'rotate-90' : ''}`}
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      aria-hidden="true"
                    >
                      <path d="M9 6l6 6-6 6" />
                    </svg>
                  </button>
                </div>
                <ul
                  id={`${id}-links`}
                  aria-labelledby={id}
                  hidden={!open}
                  className={open ? 'flex flex-col gap-0.5' : 'hidden'}
                >
                  {group.items.map((item) => (
                    <li key={item.path}>
                      <SidebarLink
                        href={item.path}
                        label={item.label}
                        icon={item.icon}
                        active={isActive(item, pathname)}
                        onNavigate={closeMenu}
                      />
                    </li>
                  ))}
                </ul>
              </div>
            );
          })}
        </nav>

        <main className="min-w-0 flex-1 px-4 py-6 lg:px-8">
          <div className="mx-auto max-w-7xl">{children}</div>
        </main>
      </div>
    </div>
  );
}

/** An id for a group heading; a label such as "Washing station" has a space, which an id may not. */
const groupId = (label: string) => `nav-group-${label.toLowerCase().replace(/\s+/g, '-')}`;

/** One link in the sidebar: an icon and a label, lit when it is the page being shown. */
function SidebarLink({
  href,
  label,
  icon,
  active,
  onNavigate,
}: {
  href: string;
  label: string;
  icon: IconName;
  active: boolean;
  onNavigate: () => void;
}) {
  return (
    <Link
      href={href}
      aria-current={active ? 'page' : undefined}
      onClick={onNavigate}
      className={`flex items-center gap-3 rounded-field px-3 py-1.5 text-sm transition-colors ${
        active
          ? 'bg-brand-soft font-semibold text-brand-dark'
          : 'font-medium text-ink hover:bg-brand-soft/60'
      }`}
    >
      <NavIcon name={icon} />
      {label}
    </Link>
  );
}
