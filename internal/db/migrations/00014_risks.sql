-- +goose Up
-- Risk register (backlog G-01..G-03, spec 5.2).

-- One risk matrix for the organization so risks from all spaces roll up
-- into one register and heat map.
CREATE TABLE risk_matrix (
    id         boolean     PRIMARY KEY DEFAULT true CHECK (id),
    config     jsonb       NOT NULL,
    updated_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Item types marked as risks get the risk section and appear in the register.
ALTER TABLE item_types ADD COLUMN is_risk boolean NOT NULL DEFAULT false;

CREATE TABLE risks (
    item_id                uuid        PRIMARY KEY REFERENCES items (id) ON DELETE CASCADE,
    space_id               uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    category               text        NOT NULL DEFAULT '',
    owner_id               uuid        REFERENCES users (id) ON DELETE SET NULL,
    threat                 text        NOT NULL DEFAULT '',
    vulnerability          text        NOT NULL DEFAULT '',
    assets                 text        NOT NULL DEFAULT '',
    likelihood             int         CHECK (likelihood BETWEEN 1 AND 10),
    impact                 int         CHECK (impact BETWEEN 1 AND 10),
    inherent_score         int         GENERATED ALWAYS AS (likelihood * impact) STORED,
    treatment              text        NOT NULL DEFAULT '' CHECK (treatment IN ('', 'mitigate', 'accept', 'transfer', 'avoid')),
    treatment_plan         text        NOT NULL DEFAULT '',
    residual_likelihood    int         CHECK (residual_likelihood BETWEEN 1 AND 10),
    residual_impact        int         CHECK (residual_impact BETWEEN 1 AND 10),
    residual_score         int         GENERATED ALWAYS AS (residual_likelihood * residual_impact) STORED,
    review_date            date,
    acceptance_status      text        NOT NULL DEFAULT '' CHECK (acceptance_status IN ('', 'pending', 'approved', 'rejected')),
    acceptance_requested_by uuid       REFERENCES users (id) ON DELETE SET NULL,
    acceptance_decided_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    acceptance_decided_at  timestamptz,
    acceptance_note        text        NOT NULL DEFAULT '',
    updated_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX risks_space_idx ON risks (space_id);
CREATE INDEX risks_pending_idx ON risks (acceptance_status) WHERE acceptance_status = 'pending';

-- +goose Down
DROP TABLE risks;
ALTER TABLE item_types DROP COLUMN is_risk;
DROP TABLE risk_matrix;
