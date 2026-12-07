-- Finding likely duplicates when a farmer is registered, fast enough to do for every one.
--
-- Under row-level security PostgreSQL will not use the trigram index on farmers.name_search: the
-- similarity operator is not marked leakproof, so it may not be applied to a row before the tenant
-- policy has passed it. Every registration therefore compared the name with every farmer on the
-- platform, and phones syncing registrations slowed to a crawl as the numbers grew.
--
-- This function runs as its owner, which the policy does not bind, so the index is used. It takes
-- the tenant check on itself: it answers only about the organization the transaction is scoped to
-- (or any, for a platform administrator), and only with ids. The caller reads the farmers
-- themselves through the policy as before.
CREATE FUNCTION farmer_duplicate_ids(p_org uuid, p_name text, p_phone text, p_nid text, p_exclude uuid)
RETURNS SETOF uuid
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
  SELECT f.id
    FROM farmers f
   WHERE (app_is_platform_admin() OR p_org = app_org_id())
     AND f.organization_id = p_org
     AND f.status <> 'merged'
     AND f.id <> p_exclude
     AND ((p_phone <> '' AND f.phone = p_phone)
       OR (p_nid <> '' AND f.national_id_index = p_nid)
       OR f.name_search % p_name)
   ORDER BY similarity(f.name_search, p_name) DESC
   LIMIT 20
$$;

REVOKE ALL ON FUNCTION farmer_duplicate_ids(uuid, text, text, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION farmer_duplicate_ids(uuid, text, text, text, uuid) TO kawaa_app;

-- The index itself must also stay cheap while farmers are being registered. By default a GIN index
-- puts new entries on a pending list to be filed later, and while that list is long PostgreSQL
-- judges the index dearer than reading every farmer, which is when it is needed most. Filing each
-- name as it arrives costs a registration very little.
ALTER INDEX farmers_name_trgm_idx SET (fastupdate = off);
SELECT gin_clean_pending_list('farmers_name_trgm_idx');
