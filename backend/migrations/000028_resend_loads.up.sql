-- A load now carries its transporter's phone number to the phones: the washing
-- station does not download transporters, which belong to collection sites.
-- Loads already on a phone have not changed, so mark them changed to send them
-- again (dispatches_change sets change_xid on any update).
UPDATE dispatches SET status = status;
