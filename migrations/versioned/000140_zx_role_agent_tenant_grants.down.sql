-- Scoped grants have no equivalent in the previous schema.
DELETE FROM zx_role_agent_grants WHERE tenant_id <> 0;

DROP INDEX zx_role_agent_grants_agent;
ALTER TABLE zx_role_agent_grants
    DROP CONSTRAINT zx_role_agent_grants_pkey,
    DROP CONSTRAINT zx_role_agent_publication_scope,
    DROP COLUMN tenant_id,
    ADD PRIMARY KEY (source_tenant_id, agent_id, role_key);
