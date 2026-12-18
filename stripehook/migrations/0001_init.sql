create schema if not exists stripe;

-- Every Stripe event delivered, once each.
create table stripe.event (
    id           text        primary key, -- evt_...
    type         text        not null,    -- e.g. account.updated
    account      text,                    -- connected account (acct_...), for Connect events
    livemode     boolean     not null,
    api_version  text,
    created      timestamptz not null,    -- when Stripe created the event
    received_at  timestamptz not null default now(),
    processed_at timestamptz,             -- when the handlers ran; null until then
    payload      jsonb       not null     -- the event
);

-- Events with handlers still to run, e.g. to replay them.
create index event_unprocessed on stripe.event (type) where processed_at is null;

-- The latest copy of each object an event carried, as data.object.
create table stripe.object (
    id            text        primary key, -- acct_..., pi_..., cus_...
    type          text        not null,    -- the object's "object" field, e.g. account
    account       text,                    -- connected account, for Connect events
    data          jsonb       not null,    -- the object
    event_id      text        not null,    -- the event it came from
    event_created timestamptz not null,    -- that event's created; older events don't overwrite
    updated_at    timestamptz not null default now()
);

create index object_type on stripe.object (type);

---- create above / drop below ----

drop table stripe.object;
drop table stripe.event;
drop schema stripe;
