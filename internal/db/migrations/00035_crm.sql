-- +goose Up
-- CRM: a separate sales module with organizations, contacts, deals in a
-- stage pipeline and activities. It lives outside spaces and has its own
-- access list: nobody sees it until a superadmin grants them a CRM role.
CREATE TABLE crm_access (
    user_id    uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    role       text        NOT NULL CHECK (role IN ('viewer', 'editor', 'manager')),
    granted_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    granted_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE crm_stages (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text        NOT NULL CHECK (name <> ''),
    position    integer     NOT NULL DEFAULT 0,
    probability integer     NOT NULL DEFAULT 0 CHECK (probability BETWEEN 0 AND 100),
    created_at  timestamptz NOT NULL DEFAULT now()
);

INSERT INTO crm_stages (name, position, probability) VALUES
    ('New lead', 0, 10),
    ('Contacted', 1, 25),
    ('Needs analysed', 2, 40),
    ('Proposal sent', 3, 60),
    ('Negotiation', 4, 80);

CREATE TABLE crm_organizations (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text        NOT NULL CHECK (name <> ''),
    website    text        NOT NULL DEFAULT '',
    phone      text        NOT NULL DEFAULT '',
    address    text        NOT NULL DEFAULT '',
    notes      text        NOT NULL DEFAULT '',
    owner_id   uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crm_organizations_name_idx ON crm_organizations (lower(name));

CREATE TABLE crm_contacts (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text        NOT NULL CHECK (name <> ''),
    email           text        NOT NULL DEFAULT '',
    phone           text        NOT NULL DEFAULT '',
    job_title       text        NOT NULL DEFAULT '',
    notes           text        NOT NULL DEFAULT '',
    organization_id uuid        REFERENCES crm_organizations (id) ON DELETE SET NULL,
    owner_id        uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crm_contacts_name_idx ON crm_contacts (lower(name));
CREATE INDEX crm_contacts_org_idx ON crm_contacts (organization_id);

CREATE TABLE crm_deals (
    id              uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    title           text          NOT NULL CHECK (title <> ''),
    value           numeric(14,2) NOT NULL DEFAULT 0 CHECK (value >= 0),
    currency        text          NOT NULL DEFAULT 'SEK' CHECK (currency ~ '^[A-Z]{3}$'),
    stage_id        uuid          NOT NULL REFERENCES crm_stages (id),
    status          text          NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'won', 'lost')),
    lost_reason     text          NOT NULL DEFAULT '',
    organization_id uuid          REFERENCES crm_organizations (id) ON DELETE SET NULL,
    contact_id      uuid          REFERENCES crm_contacts (id) ON DELETE SET NULL,
    owner_id        uuid          REFERENCES users (id) ON DELETE SET NULL,
    expected_close  date,
    position        double precision NOT NULL DEFAULT 0,
    notes           text          NOT NULL DEFAULT '',
    closed_at       timestamptz,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    updated_at      timestamptz   NOT NULL DEFAULT now()
);
CREATE INDEX crm_deals_stage_idx ON crm_deals (stage_id, position);
CREATE INDEX crm_deals_org_idx ON crm_deals (organization_id);
CREATE INDEX crm_deals_contact_idx ON crm_deals (contact_id);

CREATE TABLE crm_activities (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    kind            text        NOT NULL CHECK (kind IN ('call', 'meeting', 'email', 'task', 'note')),
    subject         text        NOT NULL CHECK (subject <> ''),
    notes           text        NOT NULL DEFAULT '',
    due_at          timestamptz,
    done            boolean     NOT NULL DEFAULT false,
    done_at         timestamptz,
    deal_id         uuid        REFERENCES crm_deals (id) ON DELETE CASCADE,
    contact_id      uuid        REFERENCES crm_contacts (id) ON DELETE CASCADE,
    organization_id uuid        REFERENCES crm_organizations (id) ON DELETE CASCADE,
    owner_id        uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_by      uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crm_activities_deal_idx ON crm_activities (deal_id);
CREATE INDEX crm_activities_contact_idx ON crm_activities (contact_id);
CREATE INDEX crm_activities_org_idx ON crm_activities (organization_id);
CREATE INDEX crm_activities_open_idx ON crm_activities (owner_id, due_at) WHERE NOT done;

-- +goose Down
DROP TABLE crm_activities;
DROP TABLE crm_deals;
DROP TABLE crm_contacts;
DROP TABLE crm_organizations;
DROP TABLE crm_stages;
DROP TABLE crm_access;
