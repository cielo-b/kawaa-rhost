-- A buyer who paid an advance was never added to the buyers list, so the buyers screen showed them
-- (it reads sales and advances too) but a sale could not choose them. Recording an advance now saves
-- the buyer; this adds the ones recorded before that.
INSERT INTO buyers (id, organization_id, name, name_key, created_by, created_at)
SELECT DISTINCT ON (organization_id, lower(btrim(buyer)))
       gen_random_uuid(), organization_id, btrim(buyer), lower(btrim(buyer)), recorded_by, received_at
  FROM buyer_advances
 WHERE btrim(buyer) <> ''
 ORDER BY organization_id, lower(btrim(buyer)), received_at DESC
ON CONFLICT (organization_id, name_key) DO NOTHING;
