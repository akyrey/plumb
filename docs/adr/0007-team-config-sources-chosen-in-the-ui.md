# The team config source is chosen in the UI, and plumb can read it from git

Status: accepted (2026-12-21). Amends [ADR 0001](0001-team-config-in-git-personal-state-in-sqlite.md): plumb now runs git, but only to clone and pull a read-only Team Config Source.

plumb used to need a folder holding `plumb.yaml` before it would start: `--config`, `$PLUMB_CONFIG` or the working directory on the command line, or a native folder picker in the desktop app, which quit when the picker was cancelled. A new user had to clone a repository, or copy the example, before seeing anything.

Now plumb always starts, and the user picks the **Team Config Source** in the UI (*⚙ → Team config source…*, or *File → Team Config Source…* in the desktop app). There are three kinds:

- **plumb's own** (`managed`): a folder plumb keeps next to its personal store (`~/.config/plumb/team-config/`). The first time it is needed, plumb fills it from the example config embedded in the binary, minus the example's placeholder `sso` section, so the UI asks for an AWS Session instead of trying a fake portal. It is the default, and it can be edited from the UI.
- **Local folder** (`folder`): any folder with `plumb.yaml`, typically a clone of the team's repository. plumb edits it and the user commits, as before.
- **Git repository** (`git`): a URL plus an optional branch and folder within the repository. plumb makes a shallow clone under `~/.config/plumb/repos/`, pulls it at start and on **Pull latest**, and treats it as **read-only**: the settings form, the `plumb.yaml` editor and *Save as Saved Query* are refused by the server (`403 read_only`) and disabled in the UI. Changes go through the repository.

The choice is stored in the personal SQLite store (`settings` table, key `config.source`), so the CLI and the desktop app share it. `--config` and `$PLUMB_CONFIG` still work and **pin** the source: the UI shows it but can't change it, and an unusable pinned folder stops plumb as before. The folder the desktop app remembered in `desktop.json` becomes the saved source the first time. A chosen source that can't be used at start (a deleted folder, an invalid config, a repository that can't be cloned) gives way to plumb's own config and a banner explaining why, so the UI can still start and fix it. A pull that fails keeps the last clone; a pulled commit with an invalid config is refused and the previous config stays in use.

**Git is the system `git` command**, not a Go implementation. It uses the user's SSH agent, keys and credential helpers, so private repositories work as they do in the terminal. plumb never prompts: `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`, and a timeout on every call. Only `https`, `ssh` and local transports are allowed (`GIT_ALLOW_PROTOCOL`). URLs that start with `-` or hold credentials are rejected (credentials would be stored and shown in plain text), and `--` comes before every URL and ref. git runs in its own session with no controlling terminal, so ssh fails on an unknown host key or a locked key instead of prompting, and the whole process group is killed at the deadline. Variables such as `GIT_DIR` inherited from the environment are dropped. A clone whose `plumb.yaml`, folder or Saved Queries are symlinks leading out of the repository is refused, so a repository can't make plumb show the user's other files. The clone belongs to plumb: a pull resets it to the fetched commit and removes stray files.

Considered and rejected:

- **Keeping the config in SQLite when configured from the UI.** It would diverge from the YAML in git and need an export path to share; a managed YAML folder reuses every editor and can be turned into a repository later.
- **go-git.** No dependency on an installed git, but authentication would become plumb's problem (SSH agent only, or tokens in the keychain) and it is a large dependency. macOS ships git, and plumb looks in the usual places when the desktop app has no `PATH`.
- **Writing to a git source and pushing.** Committing stays with the user (ADR 0001): a read-only source can't drift from the repository, and review still happens in pull requests.
