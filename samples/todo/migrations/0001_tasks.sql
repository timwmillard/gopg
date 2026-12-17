create table task (
    id           bigint      primary key generated always as identity,
    title        text        not null,
    notes        text,
    done         boolean     not null default false,
    created_at   timestamptz not null default now(),
    completed_at timestamptz
);

---- create above / drop below ----

drop table task;
