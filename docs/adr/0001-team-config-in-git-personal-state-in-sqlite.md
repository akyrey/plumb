# Team configuration as YAML in git, personal state in local SQLite

Status: accepted (2026-12-12), amended by [ADR 0007](0007-team-config-sources-chosen-in-the-ui.md) (plumb can now clone and pull a read-only team config repository, and starts without one).

Saved Queries, Canonical Fields, Log Source rules and the log group naming pattern are shared with teammates. They live as YAML files in a git repository that each user clones. Each user points the tool at that clone, and "Save as Saved Query" in the UI writes YAML into it. Personal state lives in a local SQLite file under `~/.config/plumb/`: query history, saved Trails and favourites.

We first considered one SQLite database for everything. A `.db` file can't be reviewed or merged in git, and sharing a live database would need a hosted server, which a local-only tool deliberately avoids. YAML in git gives review through PRs and version history at no cost. The tool never runs git itself, so committing and pushing stay with the user.
