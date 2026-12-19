/**
 * @file RemoveButton.tsx
 * @description The one "Remove…" button of every side panel: outline button, trash icon, a label that ends in an ellipsis because a confirmation follows, flexing to share a row. When removal is blocked it is off and `aria-describedby` points at the note that says why.
 * Used by: the container panel and the app panel's actions.
 */
import { Trash2 } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';

interface Props {
  onRemove: () => void;
  /** Off when removal is blocked; pair with `describedBy`. */
  disabled?: boolean;
  /** The id of the element that says why the button is off. */
  describedBy?: string;
}

export function RemoveButton({ onRemove, disabled = false, describedBy }: Props) {
  return (
    <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={disabled} onClick={onRemove} aria-describedby={disabled ? describedBy : undefined}>
      <Trash2 className="h-4 w-4" aria-hidden="true" />
      Remove…
    </button>
  );
}
