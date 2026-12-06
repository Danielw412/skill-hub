# HTTP API

The registry exposes a small versioned JSON API under `/v1`. The `skillhub` CLI and daemon are its only intended clients, but the API is simple enough to script against with `curl`.

## Authentication

Every request needs a bearer token:

```
Authorization: Bearer <token>
```

| Token | Allowed methods |
| --- | --- |
| `read` | `GET` |
| `write` | All methods |

A missing or wrong token returns `401` with a `WWW-Authenticate: Bearer` header. A read token on a mutating request returns `403`. Tokens are compared in constant time. Error bodies have the form `{"error": "message"}`. Every response carries `Cache-Control: no-store`.

## Data types

A **Version** is one immutable record in a skill's history:

```json
{
  "name": "meeting-notes",
  "revision": 42,
  "description": "Summarize meeting notes into decisions and action items.",
  "sha256": "3f1c…",
  "size": 2048,
  "deleted": false,
  "time": "2026-12-05T21:47:03Z"
}
```

Tombstones have `"deleted": true` and no `sha256` or `size`. `revision` comes from a single registry-wide sequence that increases with every change. Each skill's head revision is therefore the global revision at which that skill last changed.

A **Manifest** is the registry revision plus the head Version of every skill name, including tombstones:

```json
{ "revision": 42, "skills": { "skill-creator": { … }, "meeting-notes": { … } } }
```

## Endpoints

| Method and path | Token | Result |
| --- | --- | --- |
| `GET /v1/manifest` | read | Manifest |
| `GET /v1/events` | read | SSE stream of registry revisions |
| `GET /v1/skills/{name}` | read | Current archive (`application/gzip`) |
| `GET /v1/skills/{name}/versions/{rev}` | read | Archive of a specific revision |
| `GET /v1/skills/{name}/history` | read | Array of Versions, oldest first |
| `PUT /v1/skills/{name}` | write | Publish. The body is a tar.gz whose root contains `SKILL.md`. Returns the new Version. |
| `DELETE /v1/skills/{name}` | write | Append a tombstone. Returns it. |
| `POST /v1/skills/{name}/rollback/{rev}` | write | Publish the archive of `{rev}` as a new head. Returns the new Version. |

Archive responses include `ETag: "<sha256>"` and an exact `Content-Length`. Clients must check both against the manifest before using the archive.

## Preconditions

Every mutating request **must** send the revision it expects the skill's head to have:

```
If-Match: "0"      # the name has never been published
If-Match: "41"     # the current head revision, including a tombstone's revision
```

| Status | Meaning |
| --- | --- |
| `428` | `If-Match` is missing |
| `400` | `If-Match` is not a quoted decimal number |
| `412` | The head has changed. Fetch the history, merge the changes and retry with the new revision. |

A stale writer therefore cannot silently overwrite someone else's change.

## Other errors

| Status | Cause |
| --- | --- |
| `400` | Invalid archive, frontmatter, name or revision |
| `404` | Unknown skill, revision or route |
| `405` | Unsupported method for the route |
| `409` | Case-insensitive name collision, or an attempt to delete the bundled `skill-creator` |
| `413` | Upload larger than 8 MiB, or truncated |
| `503` | More than two uploads in progress. Retry shortly. |

## Event stream

`GET /v1/events` returns `text/event-stream`. The server immediately sends the current revision, then sends one event each time the registry changes:

```
id: 42
event: revision
data: 42

: keepalive

id: 43
event: revision
data: 43
```

Comment lines (`: …`) are sent every 30 seconds to keep the connection alive. Events are coalesced. After a burst of changes, a slow client may see only the latest revision, so every event means "the manifest is at least this new". A client should:

1. Open the stream **before** fetching the manifest.
2. Fetch the manifest and reconcile.
3. On each event whose revision is newer than the one it has installed, fetch the manifest again and reconcile.
4. After a disconnect, reconnect with backoff and start again at step 1.

## Example

```sh
H="Authorization: Bearer $SKILLHUB_WRITE_TOKEN"
URL=https://hub.example.ts.net:8731

curl -sH "$H" $URL/v1/manifest | jq '.skills | keys'
curl -sH "$H" $URL/v1/skills/meeting-notes -o meeting-notes.tar.gz
curl -sH "$H" -H 'If-Match: "0"' -X PUT --data-binary @new-skill.tar.gz $URL/v1/skills/new-skill
curl -NsH "$H" $URL/v1/events
```
