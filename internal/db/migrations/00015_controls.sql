-- +goose Up
-- Frameworks, control catalog and Statement of Applicability
-- (backlog G-04..G-06, spec 5.3).

-- Frameworks are shared by the whole organization. Requirements hold
-- identifiers and short titles; customers may add licensed text.
CREATE TABLE frameworks (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    key         text        NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9][a-z0-9-]{1,39}$'),
    name        text        NOT NULL,
    version     text        NOT NULL DEFAULT '',
    description text        NOT NULL DEFAULT '',
    source      text        NOT NULL DEFAULT 'import' CHECK (source IN ('library', 'import')),
    created_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE requirements (
    id           uuid NOT NULL PRIMARY KEY DEFAULT gen_random_uuid(),
    framework_id uuid NOT NULL REFERENCES frameworks (id) ON DELETE CASCADE,
    ref          text NOT NULL,
    title        text NOT NULL,
    description  text NOT NULL DEFAULT '',
    section      text NOT NULL DEFAULT '',
    position     int  NOT NULL DEFAULT 0,
    UNIQUE (framework_id, ref)
);

-- Controls are the organization's own measures, kept per space (usually
-- the ISMS or PIMS space) so space roles decide who maintains them.
CREATE TABLE controls (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id              uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    ref                   text        NOT NULL CHECK (ref <> ''),
    title                 text        NOT NULL CHECK (title <> ''),
    description           text        NOT NULL DEFAULT '',
    owner_id              uuid        REFERENCES users (id) ON DELETE SET NULL,
    status                text        NOT NULL DEFAULT 'planned'
                                      CHECK (status IN ('planned', 'in_progress', 'implemented', 'not_applicable')),
    effectiveness         text        NOT NULL DEFAULT ''
                                      CHECK (effectiveness IN ('', 'effective', 'partially_effective', 'ineffective')),
    test_frequency_months int         CHECK (test_frequency_months BETWEEN 1 AND 60),
    last_tested_at        date,
    evidence              text        NOT NULL DEFAULT '',
    created_by            uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (space_id, ref)
);

CREATE TABLE control_requirements (
    control_id     uuid NOT NULL REFERENCES controls (id) ON DELETE CASCADE,
    requirement_id uuid NOT NULL REFERENCES requirements (id) ON DELETE CASCADE,
    PRIMARY KEY (control_id, requirement_id)
);

CREATE INDEX control_requirements_requirement ON control_requirements (requirement_id);

-- Links from a control to the risks it mitigates, evidence items and the
-- policy or procedure pages that describe it.
CREATE TABLE control_links (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    control_id uuid        NOT NULL REFERENCES controls (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('mitigates', 'evidence', 'policy')),
    item_id    uuid        REFERENCES items (id) ON DELETE CASCADE,
    page_id    uuid        REFERENCES pages (id) ON DELETE CASCADE,
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((item_id IS NULL) <> (page_id IS NULL))
);

CREATE UNIQUE INDEX control_links_item ON control_links (control_id, kind, item_id) WHERE item_id IS NOT NULL;
CREATE UNIQUE INDEX control_links_page ON control_links (control_id, kind, page_id) WHERE page_id IS NOT NULL;
CREATE INDEX control_links_item_target ON control_links (item_id);

-- Statement of Applicability: whether a requirement applies in a space
-- (management system) and why. No row means applicable.
CREATE TABLE soa_entries (
    space_id       uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    requirement_id uuid        NOT NULL REFERENCES requirements (id) ON DELETE CASCADE,
    applicable     boolean     NOT NULL DEFAULT true,
    justification  text        NOT NULL DEFAULT '',
    updated_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, requirement_id)
);

-- +goose Down
DROP TABLE soa_entries;
DROP TABLE control_links;
DROP TABLE control_requirements;
DROP TABLE controls;
DROP TABLE requirements;
DROP TABLE frameworks;
