CREATE TABLE public.organizations (
    id text PRIMARY KEY CHECK (btrim(id) <> ''),
    name text NOT NULL CHECK (btrim(name) <> '')
);

CREATE TABLE public.projects (
    organization_id text NOT NULL REFERENCES public.organizations (id),
    id text NOT NULL CHECK (btrim(id) <> ''),
    name text NOT NULL CHECK (btrim(name) <> ''),
    PRIMARY KEY (organization_id, id),
    UNIQUE (organization_id, name)
);

CREATE TABLE public.project_members (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    source_instance text NOT NULL CHECK (btrim(source_instance) <> ''),
    account_id text NOT NULL CHECK (btrim(account_id) <> ''),
    can_read boolean NOT NULL DEFAULT false,
    can_review boolean NOT NULL DEFAULT false,
    can_manage boolean NOT NULL DEFAULT false,
    PRIMARY KEY (organization_id, project_id, source_instance, account_id),
    FOREIGN KEY (organization_id, project_id)
        REFERENCES public.projects (organization_id, id)
);

GRANT SELECT ON public.organizations, public.projects, public.project_members TO collie_app;
GRANT SELECT (installed_rank, version, type, success)
    ON public.flyway_schema_history TO collie_app;
