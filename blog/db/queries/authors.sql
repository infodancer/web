-- name: InsertAuthor :one
INSERT INTO blog_authors (user_key, slug, display_name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: UpdateAuthor :one
UPDATE blog_authors
SET slug = $2, display_name = $3, updated_at = now()
WHERE user_key = $1
RETURNING *;

-- name: GetAuthorByKey :one
SELECT * FROM blog_authors WHERE user_key = $1;

-- name: GetAuthorBySlug :one
SELECT * FROM blog_authors WHERE slug = $1;

-- name: ListAuthorsWithPublished :many
SELECT a.*, count(p.id) AS post_count
FROM blog_authors a
JOIN blog_posts p ON p.author_key = a.user_key
WHERE p.status = 'published' AND p.deleted_at IS NULL
GROUP BY a.user_key
ORDER BY a.display_name;

-- The remaining queries are DeleteUser.

-- DeleteUnpublishedByAuthor deletes the posts nobody else can see: drafts, and
-- posts already in the bin.
-- name: DeleteUnpublishedByAuthor :execrows
DELETE FROM blog_posts
WHERE author_key = $1 AND (status = 'draft' OR deleted_at IS NOT NULL);

-- EnsureDeletedAuthor creates the one author row that deleted users' posts move
-- to. Its key is empty, which no user's can be. A real author may already have
-- the slug, so it takes the first free one.
-- name: EnsureDeletedAuthor :exec
INSERT INTO blog_authors (user_key, slug, display_name)
SELECT '', c.slug, 'Deleted user'
FROM (SELECT n, CASE n WHEN 1 THEN 'deleted-user' ELSE 'deleted-user-' || n END AS slug
      FROM generate_series(1, 1000) AS n) AS c
WHERE NOT EXISTS (SELECT 1 FROM blog_authors a WHERE a.slug = c.slug)
ORDER BY c.n
LIMIT 1
ON CONFLICT (user_key) DO NOTHING;

-- name: CountPostsByAuthor :one
SELECT count(*) FROM blog_posts WHERE author_key = $1;

-- name: MovePostsToDeletedAuthor :execrows
UPDATE blog_posts SET author_key = '' WHERE author_key = $1;

-- name: DeleteAuthor :execrows
DELETE FROM blog_authors WHERE user_key = $1;
