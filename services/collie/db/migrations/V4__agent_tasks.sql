-- Only sanitized inputs, no credentials or result bodies. The first request
-- remains immutable even after a resume. Generation fences concurrent workers.
CREATE TABLE public.agent_tasks (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    work_id text NOT NULL,
    ticket_id text NOT NULL,
    agent_role text NOT NULL CHECK (agent_role IN ('pm','rd','reviewer','qa')),
    operation_key text NOT NULL UNIQUE,
    identity_digest text NOT NULL,
    original bytea NOT NULL,
    task_id text,
    progress bytea NOT NULL,
    generation bigint NOT NULL DEFAULT 1,
    reclaimed boolean NOT NULL DEFAULT false,
    PRIMARY KEY (organization_id,project_id,work_id,agent_role),
    UNIQUE (organization_id,project_id,task_id),
    FOREIGN KEY (organization_id,project_id,work_id)
        REFERENCES public.work_items (organization_id,project_id,id),
    FOREIGN KEY (organization_id,project_id,ticket_id)
        REFERENCES public.tickets (organization_id,project_id,id)
);

CREATE UNIQUE INDEX agent_unreclaimed ON public.agent_tasks
    (organization_id,project_id,ticket_id,agent_role) WHERE NOT reclaimed;

GRANT SELECT, INSERT ON public.agent_tasks TO collie_app;
GRANT UPDATE (task_id,progress,generation,reclaimed) ON public.agent_tasks TO collie_app;
