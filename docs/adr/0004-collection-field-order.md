# 4. A collection lists its fields in one order

- Status: accepted
- Date: 2026-11

## Context

PocketBase keeps a collection's fields in the order they were added, and the dashboard shows them
in that order. `Fields.Add` appends, so a migration that adds a field to an existing collection puts
it after `created` and `updated`. Collections drift this way one migration at a time: `playlists`
had `type`, `metadata` and `origin` after its timestamps before `owner` was added.

`orderFields` has sorted fields since the playback migration, but some migrations called it and
others did not, and nothing said it was the rule.

## Decision

Every collection lists its fields in this order:

1. `id`
2. plain fields: text, number, bool, select, JSON, file, and dates that are not autodates
3. relations
4. `created`, then `updated`

Within a group, fields keep the order they were declared in.

A new collection declares its fields in that order. A migration that adds a field to an existing
collection ends with `col.Fields = orderFields(col.Fields)` before saving it.

## Consequences

The order is schema metadata only: reordering fields moves no record data.

Migration `1813000000_order_collection_fields` brought every existing application collection into
this order; PocketBase's own system collections keep the order PocketBase gives them. A test runs
every migration and fails if any collection ends up out of order, so a migration that forgets
`orderFields` is caught before it ships.
