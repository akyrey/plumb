# Pivots and parameters use Canonical Fields, not raw JSON paths

Status: accepted (2026-12-12)

Each App's log group mixes three Log Sources (Access, Gateway, Application), and they store the same fact under different keys and types. For example, the request id is `resp_headers.X-Request-Id.0` in Access entries, `requestId` in Gateway entries and `ctx.request_id` in Application entries. The account is the string `accountId` in Gateway entries but the number `account_id` in Application entries.

The team YAML therefore defines Canonical Fields: a name, a value type, and one path per Log Source. Pivots, `{{params}}` and the filters the UI adds by clicking all use Canonical Fields. The tool expands each one into an `or` across the paths, writing a literal of the right type for each.

The alternative was letting users write raw paths everywhere. That's simpler to build, but every cross-source Drill-down would need the user to remember three spellings and two types, which is exactly the CloudWatch console friction this tool exists to remove. The cost is a mapping that has to be kept up to date when a log format changes.
