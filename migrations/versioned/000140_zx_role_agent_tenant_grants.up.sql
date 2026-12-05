ALTER TABLE zx_role_agent_grants
    ADD COLUMN tenant_id BIGINT NOT NULL DEFAULT 0,
    DROP CONSTRAINT zx_role_agent_grants_pkey,
    ADD PRIMARY KEY (tenant_id, source_tenant_id, agent_id, role_key),
    ADD CONSTRAINT zx_role_agent_publication_scope CHECK (role_key <> '' OR tenant_id = 0);

CREATE INDEX zx_role_agent_grants_agent ON zx_role_agent_grants (source_tenant_id, agent_id);
