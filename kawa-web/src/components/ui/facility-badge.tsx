import type { FacilityType } from '@/lib/models';
import { NavIcon, type IconName } from './nav-icon';

/** The glyph and tint that tell the kinds of place apart at a glance. */
const TYPE_STYLE: Record<FacilityType, { icon: IconName; tint: string }> = {
  collection_site: { icon: 'leaf', tint: 'bg-brand-soft text-brand-dark' },
  washing_station: { icon: 'building', tint: 'bg-info-soft text-info' },
  dry_mill: { icon: 'scale', tint: 'bg-warn-soft text-warn' },
  warehouse: { icon: 'box', tint: 'bg-accent-soft text-accent' },
  office: { icon: 'book', tint: 'bg-line text-muted' },
};

/** A tinted icon for a kind of place. Decorative: the type is always written beside it. */
export function FacilityBadge({ type, size = 'md' }: { type: FacilityType; size?: 'sm' | 'md' }) {
  const style = TYPE_STYLE[type];
  const box = size === 'sm' ? 'size-8 [&>svg]:size-4' : 'size-10 [&>svg]:size-5';
  return (
    <span
      aria-hidden="true"
      className={`flex shrink-0 items-center justify-center rounded-field ${box} ${style.tint}`}
    >
      <NavIcon name={style.icon} />
    </span>
  );
}
