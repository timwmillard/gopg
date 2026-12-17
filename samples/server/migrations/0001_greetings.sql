create table greetings (
    id         bigint      primary key generated always as identity,
    name       text        not null,
    message    text        not null,
    created_at timestamptz not null default now()
);

---- create above / drop below ----

drop table greetings;
