-- name: CreateKBArticle :one
insert into kb_articles (title, body, service_id, matchers)
values ($1, $2, $3, $4)
returning *;

-- name: GetKBArticle :one
select * from kb_articles where id = $1;

-- name: ListKBArticles :many
select * from kb_articles
order by updated_at desc, id desc
limit $1 offset $2;

-- name: CountKBArticles :one
select count(*) from kb_articles;

-- name: ListAllKBArticles :many
select * from kb_articles
order by updated_at desc, id desc;

-- name: UpdateKBArticle :one
update kb_articles
set title = $2,
    body = $3,
    service_id = $4,
    matchers = $5,
    updated_at = now()
where id = $1
returning *;

-- name: DeleteKBArticle :exec
delete from kb_articles where id = $1;
