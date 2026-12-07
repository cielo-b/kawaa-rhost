-- A cooperative said to have a dry mill gets a dry mill site, which its storekeeper's role is given
-- at. This puts right those recorded before that was so.
INSERT INTO facilities (id, organization_id, code, name, type)
SELECT gen_random_uuid(), o.id,
       CASE WHEN EXISTS (SELECT 1 FROM facilities f WHERE f.organization_id = o.id AND f.code = 'DRYMILL')
            THEN 'DRYMILL-' || upper(substr(md5(o.id::text), 1, 4)) ELSE 'DRYMILL' END,
       'Dry mill', 'dry_mill'
  FROM organizations o
 WHERE o.has_dry_mill
   AND NOT EXISTS (SELECT 1 FROM facilities f WHERE f.organization_id = o.id AND f.type = 'dry_mill');

-- A dry mill role given for the whole organization, or at another kind of site, reached the washing
-- stations' stock. Move it to the dry mill (the first, where there are several).
WITH mill AS (
  SELECT DISTINCT ON (organization_id) organization_id, id FROM facilities
   WHERE type = 'dry_mill' ORDER BY organization_id, (status = 'active') DESC, created_at, code
), wrong AS (
  SELECT mr.id, mr.member_id, mr.role_id, m.id AS mill_id,
         row_number() OVER (PARTITION BY mr.member_id, mr.role_id ORDER BY mr.id) AS n
    FROM member_roles mr
    JOIN roles r ON r.id = mr.role_id AND r.needs_dry_mill
    JOIN mill m ON m.organization_id = mr.organization_id
   WHERE NOT EXISTS (SELECT 1 FROM facilities f WHERE f.id = mr.facility_id AND f.type = 'dry_mill')
), spare AS (
  -- Already held at that mill, or a second copy of the same: dropped, not moved.
  SELECT w.id FROM wrong w
   WHERE w.n > 1 OR EXISTS (SELECT 1 FROM member_roles x
                             WHERE x.member_id = w.member_id AND x.role_id = w.role_id AND x.facility_id = w.mill_id)
), gone AS (
  DELETE FROM member_roles WHERE id IN (SELECT id FROM spare)
)
UPDATE member_roles mr SET facility_id = w.mill_id
  FROM wrong w WHERE mr.id = w.id AND w.id NOT IN (SELECT id FROM spare);
