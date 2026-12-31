After a code change, run the relevant tests and build checks. Once validation passes, commit the completed changes and push to the current branch. Do not push if validation fails. Never force-push.

## After a push to `main` or `beta`

The task is not done when the push succeeds. Monitor the runs for your commit until they finish, then report the result:

- `main` and `beta`: the `CI` run must pass.
- `beta`: the `Desktop macOS Release` run must also pass, and `gh release view <tag>` must show a new prerelease with its files whose `targetCommitish` is your commit. A push to `main` publishes nothing; a stable release is a manual run (see [desktop release](docs/desktop-macos-release.md)).
- If a run fails or is canceled, find the cause and solve it: rerun it when GitHub was at fault (for example, no macOS runner was free), otherwise fix the cause, validate, push, and monitor again. If a newer commit on the branch already released your change, confirm that release instead.
- Ask the user only when the fix needs them: a secret or signing certificate, a stable release, or a change outside the task.

## Isolated desktop UI checks

- Before any UI check, packaged probe, fixture session, or storage compaction test, read [desktop UI checks](docs/dev-ui-checks.md).
- Use only isolated fixture data. Never use a real user profile.
- T3 Code sets `ELECTRON_RUN_AS_NODE=1`: start Electron scripts with `env -u ELECTRON_RUN_AS_NODE`.
- A human must handle the ScreenCaptureKit picker and macOS permission prompts.

## Cloud tests

- Cloud database tests need PostgreSQL 15 or newer (migration 005 uses `security_invoker`); Homebrew on this Mac has 14. Start a disposable `postgres:18` container on a loopback port and set the four `TEST_*` URLs listed in `cloud/README.md` (Local/CI checks). Without them the database tests skip and `TestRealCopiesRequireTheUnionView` fails.
- To open a pool on another database, build the URL (`url.Parse(dsn)`, set `Path = "/"+name`). Do not change `pgxpool.Config.ConnConfig.Database` and then call `Config.ConnString()`: it returns the original DSN, so the test connects to the wrong database and can pass for the wrong reason.

## Desktop tests

- `npm test` in `desktop/` uses Node type stripping. Value imports in any module a test loads need the `.ts` extension plus the repo's `// @ts-ignore Node type stripping requires explicit TypeScript extension.` line; type-only imports need neither. A tested module cannot import tsup-only modules (for example `native-runtime.ts`); inject the value instead. A polling timer left running hangs the test process, so give each test its own state and dispose it in `t.after`.
- `npm run lint` in `desktop/` runs Biome (lint only, config in `desktop/biome.jsonc`); CI fails on its errors, not its warnings.

## Local MCP

- Before you change or check `gappd mcp`, Person facts, or Settings → Connections, read [local MCP](docs/local-mcp.md).
- A copied `~/.gappd/config.toml` keeps the real `db_path`: change it, or the copy opens the real profile.
