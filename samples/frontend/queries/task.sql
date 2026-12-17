-- name: ListTasks :many
select *
from task
order by id;

-- name: CreateTask :one
insert into task (title)
values ($1)
returning *;

-- name: ToggleTask :one
update task
set done = not done
where id = $1
returning *;

-- name: DeleteTask :execrows
delete from task
where id = $1;
