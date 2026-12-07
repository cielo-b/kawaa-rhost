'use client';

import { Attachments } from '@/components/attachments';
import { Modal, ModalBody } from '@/components/ui/modal';
import type { AttachmentOwnerType } from '@/lib/models';

/** The slips and receipts of one record, in a dialog opened from a row or a button. */
export function SlipsDialog({
  ownerType,
  ownerId,
  title,
  canAttach,
  onChanged,
  onClose,
}: {
  ownerType: AttachmentOwnerType;
  ownerId: string;
  /** What the slips are for, such as "Fuel for the truck", so the dialog says which record it is. */
  title: string;
  canAttach: boolean;
  onChanged?: () => void;
  onClose: () => void;
}) {
  return (
    <Modal label={`Slips for ${title}`} size="md" onClose={onClose}>
      <ModalBody title={title}>
        <Attachments
          ownerType={ownerType}
          ownerId={ownerId}
          canAttach={canAttach}
          onChanged={onChanged}
        />
      </ModalBody>
    </Modal>
  );
}
