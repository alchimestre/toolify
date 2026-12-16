# Shop service

## Commands

- Use pnpm, never npm.
- Never force push to `main`.
- Never edit files under `dist/`; change the source and run the build.
- Always run `pnpm test` before reporting a task as done.
- Run `pnpm lint --fix` after every edit to a `.ts` file.
- Never commit a file that contains an API key.
- Commit messages must not contain ticket IDs.
- Do not read `.env` files.

## Style

- Prefer small functions over clever ones.
- Keep answers short and matter-of-fact.
- Never sound defensive.
- Only ask a question when the code cannot answer it.
- Avoid jargon when a plain word exists.

## Facts

- The API only accepts JSON bodies.
- The staging database is refreshed only on Mondays.
- The `orders` table is the only one with soft deletes.

## Database

- NEVER run a migration against production without the `--confirm` flag.
- `--env` must be one of `staging` or `production`.
- Never run two migrations at once.
- Delete the temporary dump when the migration ends.
- No raw SQL in handlers.
