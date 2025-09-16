-- name: SaveMessage :exec
INSERT INTO messages (topic, payload, timestamp) VALUES (?, ?, ?);

-- name: GetLatestMessages :many
SELECT * FROM messages
WHERE topic = ?
ORDER BY timestamp DESC
LIMIT ?;
