-- name: ListTasks :many
select *
from task
where sqlc.narg(done)::boolean is null or done = sqlc.narg(done)
order by id;

-- name: GetTask :one
select *
from task
where id = $1;

-- name: CreateTask :one
insert into task (title, notes)
values ($1, $2)
returning *;

-- name: UpdateTask :one
-- Fields that are null are left as they are. Empty notes clear the notes.
-- completed_at is kept if the task was already done.
update task
set
    title = coalesce(sqlc.narg(title), title),
    notes = nullif(coalesce(sqlc.narg(notes), notes), ''),
    done = coalesce(sqlc.narg(done), done),
    completed_at = case
        when coalesce(sqlc.narg(done), done) then coalesce(completed_at, now())
    end
where id = @id
returning *;

-- name: DeleteTask :execrows
delete from task
where id = $1;
