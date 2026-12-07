-- The washing stations an agent delivers coffee to.
--
-- A cooperative may run several stations. An agent given one or more here may send coffee to those only;
-- an agent with none may send to any, as before. This is not an assignment: it grants no role at the
-- station, it only says where the agent's loads may go.
CREATE TABLE agent_delivery_stations (
  organization_id uuid NOT NULL,
  agent_id        uuid NOT NULL,
  facility_id     uuid NOT NULL,
  added_by        uuid NOT NULL REFERENCES users (id),
  added_at        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (agent_id, facility_id),
  FOREIGN KEY (agent_id, organization_id) REFERENCES field_agents (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);

ALTER TABLE agent_delivery_stations ENABLE ROW LEVEL SECURITY;
CREATE POLICY agent_delivery_stations_tenant ON agent_delivery_stations
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, DELETE ON agent_delivery_stations TO kawaa_app;
