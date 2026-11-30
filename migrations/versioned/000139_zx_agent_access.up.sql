CREATE TABLE zx_role_agent_grants (
    -- The empty key is reserved for the platform publication marker.
    role_key TEXT NOT NULL CHECK (role_key = '' OR length(btrim(role_key)) > 0),
    agent_id VARCHAR(36) NOT NULL,
    source_tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    granted_by VARCHAR(36) REFERENCES users(id) ON DELETE SET NULL,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_tenant_id, agent_id, role_key),
    FOREIGN KEY (agent_id, source_tenant_id) REFERENCES custom_agents(id, tenant_id) ON DELETE CASCADE
);

CREATE TABLE zx_agent_access_requests (
    id UUID PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    agent_id VARCHAR(36) NOT NULL,
    source_tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    reason TEXT NOT NULL DEFAULT '',
    reviewed_by VARCHAR(36) REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    review_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (agent_id, source_tenant_id) REFERENCES custom_agents(id, tenant_id) ON DELETE CASCADE,
    UNIQUE (id, user_id, tenant_id, agent_id, source_tenant_id)
);
CREATE UNIQUE INDEX zx_agent_access_requests_pending
    ON zx_agent_access_requests (user_id, tenant_id, source_tenant_id, agent_id) WHERE status = 'pending';
CREATE INDEX zx_agent_access_requests_user_history ON zx_agent_access_requests (user_id, tenant_id, created_at DESC);
CREATE INDEX zx_agent_access_requests_review_queue ON zx_agent_access_requests (status, created_at, id);

CREATE TABLE zx_user_agent_grants (
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    agent_id VARCHAR(36) NOT NULL,
    source_tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    request_id UUID NOT NULL,
    granted_by VARCHAR(36) REFERENCES users(id) ON DELETE SET NULL,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, tenant_id, source_tenant_id, agent_id),
    FOREIGN KEY (request_id, user_id, tenant_id, agent_id, source_tenant_id)
        REFERENCES zx_agent_access_requests(id, user_id, tenant_id, agent_id, source_tenant_id) ON DELETE CASCADE
);
CREATE INDEX zx_user_agent_grants_agent ON zx_user_agent_grants (source_tenant_id, agent_id);
