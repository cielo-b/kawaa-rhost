import { Button } from '@/components/ui/button';

/**
 * The button on a row that opens its slips: how many there are, or an invitation to attach one, or a plain
 * note that there is none for someone who may only look.
 */
export function SlipButton({
  count,
  canAttach,
  title,
  onPress,
}: {
  count: number;
  canAttach: boolean;
  /** What the slips are for, read out to a screen reader after the label. */
  title: string;
  onPress: () => void;
}) {
  if (count === 0 && !canAttach) return <span className="text-xs text-muted">No slip</span>;
  return (
    <Button variant="ghost" size="sm" onPress={onPress}>
      {count > 0 ? `Slips (${count})` : 'Attach slip'} <span className="sr-only">for {title}</span>
    </Button>
  );
}
