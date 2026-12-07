-- A washing station is a branch: the collection sites that feed it are put in that branch, and a role
-- at the station covers them. Stations recorded without one get their own here.
DO $$
DECLARE
  s record;
  b uuid;
  c text;
BEGIN
  FOR s IN SELECT id, organization_id, code, name FROM facilities
            WHERE type = 'washing_station' AND branch_id IS NULL ORDER BY created_at, code LOOP
    SELECT br.id INTO b FROM branches br
     WHERE br.organization_id = s.organization_id AND br.code = s.code
       AND NOT EXISTS (SELECT 1 FROM facilities x WHERE x.branch_id = br.id AND x.type = 'washing_station');
    IF b IS NULL THEN
      b := gen_random_uuid();
      c := s.code;
      IF EXISTS (SELECT 1 FROM branches WHERE organization_id = s.organization_id AND code = c) THEN
        c := left(c, 23) || '-' || upper(right(b::text, 8));
      END IF;
      INSERT INTO branches (id, organization_id, code, name) VALUES (b, s.organization_id, c, s.name);
    END IF;
    UPDATE facilities SET branch_id = b, updated_at = now() WHERE id = s.id;
    b := NULL;
  END LOOP;
END $$;
