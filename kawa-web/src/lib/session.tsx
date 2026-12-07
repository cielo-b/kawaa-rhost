'use client';

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from 'react';

import { api } from './api';
import type {
  AdminLevel,
  LoginResult,
  Me,
  OrgSummary,
  Tokens,
  TwoFactorChallenge,
  TwoFactorSetup,
  EnrolledLogin,
  User,
} from './models';
import type { Permissions } from './nav';
import { approvesOnSave } from './pricing';
import { ApiError } from './problem';
import { deviceId, tokenStore, tokensOf } from './tokens';
import { isChallenge, type SecondFactor } from './two-factor';

/**
 * The signed-in user: who they are, which organization they are working in and
 * what they may do. Every screen reads permissions from here rather than
 * checking role names, matching the backend's rule that code checks
 * permissions (see the kawaa repo's backend/README.md).
 */
export interface SessionValue extends Permissions {
  /** Null until /me has been loaded (or after signing out). */
  me: Me | null;
  /** True while /me is in flight. */
  loading: boolean;
  /**
   * False until the first /me attempt has settled. Guards wait for it, so a
   * bookmarked page does not flash the sign-in screen on the way in.
   */
  ready: boolean;
  signedIn: boolean;
  /**
   * Signed in, but the profile could not be loaded for a reason that should pass: a busy server or
   * a lost connection. It is asked for again until it comes.
   */
  unreachable: boolean;
  user: User | null;
  organizations: OrgSummary[];
  activeOrganizationId: string | null;
  activeOrganization: OrgSummary | null;
  isPlatformAdmin: boolean;
  isRegulator: boolean;
  /** The active organization mills its own parchment. */
  hasDryMill: boolean;
  /**
   * The tier this user administers, or null for an ordinary member.
   * 'system' runs the platform, 'national' onboards and supports cooperatives.
   */
  adminLevel: AdminLevel | null;
  /**
   * Always empty: Rwanda is the only country, so the national tier names none.
   * Kept because the API sends it and a second country would fill it in.
   */
  adminCountryCodes: string[];
  /**
   * A platform administrator with no active organization: they manage the
   * platform itself rather than one cooperative's data.
   */
  inPlatformMode: boolean;
  /** The tiers this user may create an admin at, as the server states them. */
  creatableAdminLevels: AdminLevel[];
  /**
   * Signed in, belongs to organizations, but none is active yet: the API leaves
   * it unset for a member of several, so they must pick one.
   */
  mustChooseOrganization: boolean;
  /** Signed in but a member of nothing, so there is nothing to show. */
  hasNoOrganization: boolean;
  /** Whether a permission is held for the whole organization, not only at some sites. */
  canOrgWide: (code: string) => boolean;
  /** The sites a permission covers, or null when it covers every site. */
  facilitiesFor: (code: string) => string[] | null;
  /**
   * Whether a price this user proposes takes effect at once.
   *
   * True only where the active organization has the four-eyes rule turned off
   * *and* this user could have approved the price anyway. Both halves matter:
   * the setting shortcuts the second person, it never grants the power, so
   * someone holding `pricing.create` alone still waits for an approver.
   */
  pricesApproveOnSave: boolean;
  refreshMe: () => Promise<Me | null>;
  /**
   * Checks the password. Someone with two-factor sign-in on gets a challenge back
   * instead of a session, and finishes with `verifyTwoFactor`.
   */
  signIn: (identifier: string, password: string) => Promise<SignInOutcome>;
  /** Answers a challenge with a code from the app, or a backup code, and signs in. */
  verifyTwoFactor: (challengeToken: string, factor: SecondFactor) => Promise<Me | null>;
  /** For someone made to set two-step up: the secret to scan, until they have. */
  enrollSetup: (challengeToken: string) => Promise<TwoFactorSetup>;
  /**
   * Proves the code and returns the backup codes. The session is not started until `start` is
   * called, so the codes can be shown first: starting it leaves the sign-in page.
   */
  enrollEnable: (
    challengeToken: string,
    code: string,
  ) => Promise<{ backupCodes: string[]; start: () => Promise<Me | null> }>;
  switchOrganization: (organizationId: string | null) => Promise<Me | null>;
  signOut: () => Promise<void>;
}

/** Signed in (with the loaded profile, or null if it has none yet), or asked for a code first. */
export type SignInOutcome =
  { kind: 'signed-in'; me: Me | null } | { kind: 'two-factor'; challenge: TwoFactorChallenge };

const SessionContext = createContext<SessionValue | null>(null);

const FIRST_RETRY_MS = 2000;
const MAX_RETRY_MS = 30_000;

export function SessionProvider({ children }: { children: ReactNode }) {
  const tokens = useSyncExternalStore<Tokens | null>(
    tokenStore.subscribe,
    tokenStore.snapshot,
    tokenStore.serverSnapshot,
  );

  const [loadedMe, setMe] = useState<Me | null>(null);
  const [loading, setLoading] = useState(false);
  const [ready, setReady] = useState(false);
  /** How many times in a row /me has failed for a passing reason. */
  const [failures, setFailures] = useState(0);

  const signedIn = tokens !== null;
  const unreachable = signedIn && loadedMe === null && failures > 0;

  /** Loads /me into the session. Called after signing in and on app start. */
  const refreshMe = useCallback(async (): Promise<Me | null> => {
    if (!tokenStore.snapshot()) {
      setMe(null);
      setFailures(0);
      return null;
    }
    setLoading(true);
    try {
      const loaded = await api.get<Me>('/me');
      setMe(loaded);
      setFailures(0);
      return loaded;
    } catch (e) {
      // 401 means the session is gone; the fetch client has already cleared it.
      if (e instanceof ApiError && (e.status === 401 || e.status === 403)) {
        setMe(null);
        setFailures(0);
        return null;
      }
      setFailures((n) => n + 1);
      throw e;
    } finally {
      setLoading(false);
    }
  }, []);

  // One /me on start, so a page opened straight from a bookmark knows the
  // user's permissions before it decides whether to show itself. It runs
  // exactly once, which is what the ref guards.
  const started = useRef(false);
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void (async () => {
      if (tokenStore.snapshot()) {
        try {
          await refreshMe();
        } catch {
          // Unreachable API: the guards say so, and it is tried again below.
        }
      }
      setReady(true);
    })();
  }, [refreshMe]);

  // Tried again after growing pauses, each cut short by a random part so that browsers which
  // lost the server together do not all come back at once.
  useEffect(() => {
    if (!unreachable) return;
    const longest = Math.min(FIRST_RETRY_MS * 2 ** (failures - 1), MAX_RETRY_MS);
    const timer = setTimeout(
      () => void refreshMe().catch(() => {}),
      (longest * (1 + Math.random())) / 2,
    );
    return () => clearTimeout(timer);
  }, [unreachable, failures, refreshMe]);

  /** Keeps the tokens a finished sign-in returned and loads who they belong to. */
  const startSession = useCallback(
    (result: LoginResult): Promise<Me | null> => {
      setFailures(0);
      tokenStore.set(tokensOf(result));
      // The API puts a member of exactly one organization straight into it, and
      // deliberately leaves a platform administrator in platform mode. Someone
      // in several arrives with none active and picks one in the shell.
      return refreshMe();
    },
    [refreshMe],
  );

  const signIn = useCallback(
    async (identifier: string, password: string): Promise<SignInOutcome> => {
      const result = await api.post<LoginResult | TwoFactorChallenge>('/auth/login', {
        identifier: identifier.trim(),
        password,
        device_id: deviceId(),
      });
      if (isChallenge(result)) return { kind: 'two-factor', challenge: result };
      return { kind: 'signed-in', me: await startSession(result) };
    },
    [startSession],
  );

  const verifyTwoFactor = useCallback(
    async (challengeToken: string, factor: SecondFactor): Promise<Me | null> => {
      const result = await api.post<LoginResult>('/auth/2fa/verify', {
        challenge_token: challengeToken,
        ...factor,
      });
      return startSession(result);
    },
    [startSession],
  );

  const enrollSetup = useCallback(
    (challengeToken: string) =>
      api.post<TwoFactorSetup>('/auth/2fa/enroll/setup', { challenge_token: challengeToken }),
    [],
  );

  const enrollEnable = useCallback(
    async (challengeToken: string, code: string) => {
      const result = await api.post<EnrolledLogin>('/auth/2fa/enroll/enable', {
        challenge_token: challengeToken,
        code,
      });
      return { backupCodes: result.backup_codes, start: () => startSession(result) };
    },
    [startSession],
  );

  /**
   * Works in the chosen organization from now on. The API issues a new access
   * token scoped to it, so this is a real change of context, not a UI filter.
   * A null id puts a platform administrator back into platform mode; the API
   * refuses it for anyone else.
   */
  const switchOrganization = useCallback(
    async (organizationId: string | null): Promise<Me | null> => {
      const next = await api.post<Tokens>('/auth/switch-organization', {
        organization_id: organizationId,
        device_id: deviceId(),
      });
      tokenStore.set(tokensOf(next));
      return refreshMe();
    },
    [refreshMe],
  );

  const signOut = useCallback(async (): Promise<void> => {
    try {
      await api.post('/auth/logout');
    } catch {
      // Signing out of this browser must work even when the API is unreachable.
    }
    tokenStore.set(null);
    setMe(null);
    setFailures(0);
  }, []);

  const value = useMemo<SessionValue>(() => {
    // A failed token renewal clears the store, which ends the session whatever
    // /me last said, so the two are read together rather than kept in step.
    const me = signedIn ? loadedMe : null;

    const organizations = me?.organizations ?? [];
    const activeOrganizationId = me?.active_organization_id ?? null;
    const isPlatformAdmin = me?.user.is_platform_admin ?? false;

    const adminLevel: AdminLevel | null = me?.admin_level ?? (isPlatformAdmin ? 'system' : null);

    const grantFor = (code: string) => me?.permissions.find((p) => p.code === code);

    /**
     * Whether the user holds a permission. With a facility, the grant must
     * cover that site; without one, holding it anywhere is enough (for showing
     * a menu).
     */
    const can = (code: string, facilityId?: string | null): boolean => {
      const grant = grantFor(code);
      if (!grant) return false;
      if (!facilityId) return true;
      return grant.all_facilities || grant.facility_ids.includes(facilityId);
    };

    return {
      me,
      loading,
      ready,
      signedIn,
      unreachable,
      user: me?.user ?? null,
      organizations,
      activeOrganizationId,
      activeOrganization: activeOrganizationId
        ? (organizations.find((o) => o.id === activeOrganizationId) ?? null)
        : null,
      isPlatformAdmin,
      hasDryMill: organizations.find((o) => o.id === activeOrganizationId)?.has_dry_mill === true,
      isRegulator:
        activeOrganizationId !== null &&
        organizations.find((o) => o.id === activeOrganizationId)?.type === 'regulator',
      // A system admin is exactly a platform admin, so the tier still reads
      // correctly against an API that does not send admin_level yet.
      adminLevel,
      adminCountryCodes: me?.admin_country_codes ?? [],
      creatableAdminLevels: me?.creatable_admin_levels ?? [],
      mustChooseOrganization:
        activeOrganizationId === null && !isPlatformAdmin && organizations.length > 0,
      hasNoOrganization:
        activeOrganizationId === null && adminLevel === null && organizations.length === 0,
      /**
       * A platform administrator with no active organization: they manage the
       * platform itself (organizations) rather than one cooperative's data.
       */
      inPlatformMode: isPlatformAdmin && activeOrganizationId === null,
      /**
       * The same, widened to the country tier. A country administrator belongs
       * to no organization by design, which is why this and not
       * `hasNoOrganization` describes them.
       */
      inAdminMode: adminLevel !== null && activeOrganizationId === null,
      can,
      canAny: (...codes: string[]) => codes.some((c) => can(c)),
      canOrgWide: (code: string) => grantFor(code)?.all_facilities === true,
      facilitiesFor: (code: string) => {
        const grant = grantFor(code);
        if (!grant) return [];
        return grant.all_facilities ? null : grant.facility_ids;
      },
      pricesApproveOnSave: approvesOnSave(
        activeOrganizationId
          ? (organizations.find((o) => o.id === activeOrganizationId) ?? null)
          : null,
        grantFor('pricing.approve')?.all_facilities === true,
      ),
      refreshMe,
      signIn,
      verifyTwoFactor,
      enrollSetup,
      enrollEnable,
      switchOrganization,
      signOut,
    };
  }, [
    loadedMe,
    loading,
    ready,
    signedIn,
    unreachable,
    refreshMe,
    signIn,
    verifyTwoFactor,
    enrollSetup,
    enrollEnable,
    switchOrganization,
    signOut,
  ]);

  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): SessionValue {
  const session = useContext(SessionContext);
  if (!session) throw new Error('useSession must be used inside <SessionProvider>.');
  return session;
}
