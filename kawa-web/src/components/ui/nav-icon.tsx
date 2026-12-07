/**
 * The menu's icons, drawn inline.
 *
 * Inline rather than from an icon package: a few small glyphs do not justify a
 * dependency, and these inherit `currentColor` so they follow the active and
 * hover colours without any extra wiring.
 */
export type IconName =
  | 'shield'
  | 'building'
  | 'branches'
  | 'pin'
  | 'leaf'
  | 'users'
  | 'badge'
  | 'truck'
  | 'key'
  | 'calendar'
  | 'tag'
  | 'scale'
  | 'wallet'
  | 'note'
  | 'home'
  | 'sliders'
  | 'book'
  | 'coins'
  | 'box'
  | 'receipt'
  | 'chart'
  | 'inbox'
  | 'phone';

/** Outline paths on a 24×24 grid, stroked rather than filled. */
const PATHS: Record<IconName, string> = {
  shield: 'M12 3l7 3v5c0 4.6-2.9 8.2-7 10-4.1-1.8-7-5.4-7-10V6l7-3z M9 12l2 2 4-4',
  building: 'M4 21V4h9v17 M13 9h7v12 M7 8h3 M7 12h3 M7 16h3 M16 13h1 M16 17h1',
  branches: 'M6 4v5a3 3 0 003 3h6a3 3 0 013 3v5 M6 4h0 M18 20h0 M4 4h4 M16 20h4 M15 12h5',
  pin: 'M12 21c4-4.2 7-7.6 7-11a7 7 0 10-14 0c0 3.4 3 6.8 7 11z M12 12.5a2.5 2.5 0 100-5 2.5 2.5 0 000 5z',
  leaf: 'M12 21v-7 M12 14c0-4.4 3.1-7 7-7 0 4.4-3.1 7-7 7z M12 14c0-3.3-2.7-6-6-6 0 3.3 2.7 6 6 6z',
  users:
    'M9 11a3.5 3.5 0 100-7 3.5 3.5 0 000 7z M3 20a6 6 0 0112 0 M16.5 11.5a3 3 0 100-6 M18 20a5.5 5.5 0 00-2-4.3',
  badge:
    'M4 6h16v13H4z M4 6l0-1h16v1 M9 12a2 2 0 100-4 2 2 0 000 4z M6 16c.6-1.6 1.8-2.4 3-2.4s2.4.8 3 2.4 M14 10h4 M14 13h4',
  truck:
    'M3 7h11v9H3z M14 10h3.2l2.8 3v3h-6z M7 19a1.8 1.8 0 100-3.6 1.8 1.8 0 000 3.6z M17.5 19a1.8 1.8 0 100-3.6 1.8 1.8 0 000 3.6z',
  key: 'M14.5 10.5a4 4 0 10-4.1 4l1.1 1.1 1.5-.1.1 1.5 1.5.1-.1 1.5 1.6.2.9-.9v-2.1l-4-4z M16 8.5h0',
  calendar: 'M4 6h16v15H4z M4 10h16 M8 3v4 M16 3v4 M8 14h3 M8 17h3 M14 14h2',
  tag: 'M4 11.5V4h7.5l8 8-7.5 7.5-8-8z M8 8h0',
  scale: 'M12 4v16 M8 20h8 M12 7L5 9l2.5 5h-5L5 9 M12 7l7 2-2.5 5h5L19 9',
  wallet: 'M4 7h13a2 2 0 012 2v8a2 2 0 01-2 2H4z M4 7V6a1 1 0 011-1h10v2 M16 13h3',
  note: 'M6 3h9l4 4v14H6z M15 3v4h4 M9 12h7 M9 16h7',
  home: 'M4 11l8-7 8 7 M6 10v10h12V10 M10 20v-5h4v5',
  sliders: 'M5 4v16 M12 4v16 M19 4v16 M3 9h4 M10 15h4 M17 8h4',
  book: 'M5 4h11a3 3 0 013 3v13H8a3 3 0 01-3-3z M5 17a3 3 0 013-3h11 M9 8h6',
  coins:
    'M12 10c4.4 0 8-1.3 8-3s-3.6-3-8-3-8 1.3-8 3 3.6 3 8 3z M4 7v5c0 1.7 3.6 3 8 3s8-1.3 8-3V7 M4 12v5c0 1.7 3.6 3 8 3s8-1.3 8-3v-5',
  box: 'M4 8l8-4 8 4v9l-8 4-8-4z M4 8l8 4 8-4 M12 12v9',
  receipt: 'M6 3h12v18l-3-2-3 2-3-2-3 2z M9 8h6 M9 12h6 M9 16h3',
  chart: 'M4 20V10 M10 20V4 M16 20v-7 M22 20H2',
  inbox: 'M3 13l3-8h12l3 8 M3 13v6h18v-6 M3 13h5l1 2h6l1-2h5',
  phone: 'M8 2h8a1.5 1.5 0 011.5 1.5v17A1.5 1.5 0 0116 22H8a1.5 1.5 0 01-1.5-1.5v-17A1.5 1.5 0 018 2z M11 19h2',
};

export function NavIcon({ name }: { name: IconName }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      className="size-[18px] shrink-0 opacity-80"
      aria-hidden="true"
    >
      <path d={PATHS[name]} />
    </svg>
  );
}
