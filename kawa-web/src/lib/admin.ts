/**
 * The decisions that follow from which admin tier the signed-in user holds.
 *
 * Plain functions rather than logic inside the screens, because they are the
 * rules worth testing. The server enforces them too — see the backend's
 * RequireSystemAdmin and RequireAdminTier — so these only keep the UI honest
 * about what it offers.
 */
import { ADMIN_LEVELS, type AdminLevel } from './models';

/**
 * The tiers this user may appoint an administrator at, as options.
 *
 * The order follows ADMIN_LEVELS rather than whatever order the server sent.
 * Only the system tier may appoint anyone, so for everyone else the API sends
 * an empty list and this offers nothing.
 */
export function creatableLevelOptions(
  creatableAdminLevels: AdminLevel[],
): { value: AdminLevel; label: string }[] {
  return ADMIN_LEVELS.filter((l) => creatableAdminLevels.includes(l.value)).map((l) => ({
    value: l.value,
    label: l.label,
  }));
}
