-- Searching farmers by part of a name, using the name index.
--
-- Two things kept farmers_name_trgm_idx from being used. LIKE, like the similarity operator, is not
-- leakproof, so under row-level security every farmer on the platform was read before it could be
-- applied (see 000073). And "name_search LIKE ALL (patterns)" cannot use an index in any case.
--
-- This function runs as its owner, with the same tenant check as farmer_duplicate_ids, and answers
-- only with ids. The caller reads the farmers through the policy, with its own site and status
-- filters, so it returns every match and leaves the limiting to the caller.
CREATE FUNCTION farmer_name_ids(p_org uuid, p_patterns text[])
RETURNS SETOF uuid
LANGUAGE plpgsql
STABLE
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
  IF NOT (app_is_platform_admin() OR p_org IS NOT DISTINCT FROM app_org_id()) THEN
    RETURN;
  END IF;
  -- The longest pattern is given to the index, as likely the rarest; the rest filter what it finds.
  -- EXECUTE plans each search for the words actually sought: how much the index helps depends on them.
  RETURN QUERY EXECUTE
    'SELECT f.id FROM farmers f
      WHERE f.organization_id = $1
        AND f.name_search LIKE (SELECT p FROM unnest($2) p ORDER BY length(p) DESC LIMIT 1)
        AND f.name_search LIKE ALL ($2)'
    USING p_org, p_patterns;
END
$$;

REVOKE ALL ON FUNCTION farmer_name_ids(uuid, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION farmer_name_ids(uuid, text[]) TO kawaa_app;
