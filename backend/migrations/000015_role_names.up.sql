-- The role names the cooperatives actually use.
--
-- Only the display names change. Codes stay as they are, because application
-- code references them (server.go grants "organization_admin", siteaccess
-- grants "field_agent"), and so do the permission sets: these roles already do
-- the right work, they were simply named after the system rather than after
-- the job.
--
-- The mapping, and why each one fits what it already holds:
--
--   field_agent             -> Agent         collection.create, farmer.create,
--                                            dispatch.create, transport.handover
--   finance_officer         -> Accountant    cash.count, cash.float.issue,
--                                            payment.create/execute, transport.pay
--   washing_station_staff   -> Receptionist  dispatch.receive: takes in arriving loads
--   washing_station_manager -> Production    dispatch.receive, collection.verify,
--                                            dispatch.create: the flow of coffee
--                                            through a station, including settling a
--                                            load that lost more than the tolerance
--   warehouse_manager       -> Storekeeper   inventory.adjust, inventory.transfer
--   organization_admin      -> Director       every permission
--
-- The seeded roles that are not in that list keep their names: cooperative_admin,
-- collection_site_manager, finance_manager, quality_inspector, export_manager,
-- auditor and transporter.
--
-- Nothing in the dashboard needs changing for this: it reads Role.name from
-- GET /roles, so a renamed role shows up on its own.

UPDATE roles SET name = 'Agent'        WHERE code = 'field_agent'             AND organization_id IS NULL;
UPDATE roles SET name = 'Accountant'   WHERE code = 'finance_officer'         AND organization_id IS NULL;
UPDATE roles SET name = 'Receptionist' WHERE code = 'washing_station_staff'   AND organization_id IS NULL;
UPDATE roles SET name = 'Production'   WHERE code = 'washing_station_manager' AND organization_id IS NULL;
UPDATE roles SET name = 'Storekeeper'  WHERE code = 'warehouse_manager'       AND organization_id IS NULL;
UPDATE roles SET name = 'Director'     WHERE code = 'organization_admin'      AND organization_id IS NULL;
